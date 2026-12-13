// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

// Package autofetch is panfleto's fetch fallback chain: the one function both the poll path and the
// Download button use to get an article's content. Step one is Miniflux's own scraper, unchanged;
// the steps after it come from FETCH_FALLBACK_CHAIN and normally run only when step one came back thin.
// Roadmap/01-reading-experience/article-autofetch (D1, D3).
package autofetch // import "miniflux.app/v2/internal/reader/autofetch"

import (
	"context"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/model"
	"miniflux.app/v2/internal/reader/fetcher"
	"miniflux.app/v2/internal/reader/sanitizer"
	"miniflux.app/v2/internal/reader/scraper"
	"miniflux.app/v2/internal/urllib"
)

// SourceDirect names step one in the log.
const SourceDirect = "direct"

// step fetches pageURL through one fallback service. It returns empty content, never an error, on a
// miss: a fallback that fails the fetch is worse than no fallback.
type step func(pageURL string) (baseURL, content string)

// Swapped out by tests.
var (
	scrapeWebsite      = scraper.ScrapeWebsite
	fallbackSteps      = map[string]step{"unwall": fetchFromUnwall, "wallhop": fetchFromWallhop}
	lookupFallbackHost = func(host string) ([]net.IP, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		ips := make([]net.IP, 0, len(addresses))
		for _, address := range addresses {
			ips = append(ips, address.IP)
		}
		return ips, nil
	}
)

// TextLength counts the characters of text in an HTML fragment.
func TextLength(content string) int {
	return utf8.RuneCountInString(sanitizer.StripTags(content))
}

// IsThin reports whether content is too short to be the article (A2: a teaser, not a story).
func IsThin(content string) bool {
	return TextLength(content) < config.Opts.FetchThinContentThreshold()
}

// Fetch returns an article's content: the direct scrape if it isn't thin, otherwise the first
// fallback that isn't, otherwise the longest non-empty result. The error is step one's, and it is
// only returned when no step produced anything.
//
// The fallbacks only run for a feed that sends no credentials: a private feed's article links can carry
// per-subscriber tokens, and those must not be handed to a third party.
func Fetch(requestBuilder *fetcher.RequestBuilder, feed *model.Feed, pageURL string) (baseURL, content string, err error) {
	return fetch(requestBuilder, feed, pageURL, false)
}

// FetchWithFallback runs the configured providers even when the direct scrape clears Miniflux's raw
// text threshold. Editorial uses it when its cleaner still considers that body incomplete.
func FetchWithFallback(requestBuilder *fetcher.RequestBuilder, feed *model.Feed, pageURL string) (baseURL, content string, err error) {
	return fetch(requestBuilder, feed, pageURL, true)
}

func fetch(requestBuilder *fetcher.RequestBuilder, feed *model.Feed, pageURL string, forceFallback bool) (baseURL, content string, err error) {
	scraperRules := feed.ScraperRules
	baseURL, content, err = scrapeWebsite(requestBuilder, pageURL, scraperRules)
	source := SourceDirect
	if err != nil || content == "" {
		source = ""
	}

	if err == nil && !IsThin(content) && !forceFallback {
		logSource(pageURL, source, content)
		return baseURL, content, nil
	}

	chain := config.Opts.FetchFallbackChain()
	if feed.Username != "" || feed.Password != "" || feed.Cookie != "" {
		chain = nil
	}
	if len(chain) > 0 && !isSafeFallbackURL(pageURL) {
		chain = nil
	}

	hasCompleteFallback := false
	completeFallbackLength := 0
	for _, name := range chain {
		fetchStep, ok := fallbackSteps[name]
		if !ok {
			continue
		}

		stepBaseURL, stepContent := fetchStep(pageURL)
		if stepContent == "" {
			continue
		}
		stepIsThin := IsThin(stepContent)
		if forceFallback {
			// Editorial can still clean a raw-thick result down to a teaser, so exhaust
			// the configured providers. This API returns one candidate, so prefer the
			// longest complete provider result; if none is complete, keep the longest
			// non-empty result.
			if stepIsThin {
				if hasCompleteFallback || TextLength(stepContent) <= TextLength(content) {
					continue
				}
			} else {
				stepLength := TextLength(stepContent)
				if hasCompleteFallback && stepLength <= completeFallbackLength {
					continue
				}
				hasCompleteFallback = true
				completeFallbackLength = stepLength
			}
		} else {
			if TextLength(stepContent) <= TextLength(content) {
				continue
			}
		}

		baseURL, content, err, source = stepBaseURL, stepContent, nil, name
		if !forceFallback && !stepIsThin {
			break
		}
	}

	logSource(pageURL, source, content)
	return baseURL, content, err
}

// isSafeFallbackURL prevents credentials and private targets from leaving Miniflux through any
// third-party provider. The direct scraper still gets first-party access to the URL.
func isSafeFallbackURL(rawURL string) bool {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		return false
	}

	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	ipHost := strings.Split(host, "%")[0]
	if ip := net.ParseIP(ipHost); ip != nil {
		if urllib.IsNonPublicIP(ip) {
			return false
		}
	} else if isNonCanonicalIPLiteral(host) {
		return false
	} else {
		// Validate every current DNS answer immediately before each provider request. This
		// also rejects rebinding hostnames with mixed public and private answers.
		ips, err := lookupFallbackHost(host)
		if err != nil || len(ips) == 0 {
			return false
		}
		for _, ip := range ips {
			if urllib.IsNonPublicIP(ip) {
				return false
			}
		}
	}

	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return false
	}
	for key := range query {
		if isSensitiveQueryKey(key) {
			return false
		}
	}
	return true
}

func isSensitiveQueryKey(key string) bool {
	lower := strings.ToLower(key)
	for _, sensitive := range []string{
		"token", "secret", "password", "api_key", "apikey", "signature", "credential", "session", "jwt",
		"access_key", "accesskey", "googleaccessid", "awsaccesskeyid", "key-pair-id", "policy", "x-amz-", "x-goog-", "hdnts", "hdnea",
	} {
		if strings.Contains(lower, sensitive) {
			return true
		}
	}
	if lower == "auth" || strings.HasPrefix(lower, "auth_") || strings.HasPrefix(lower, "auth-") ||
		strings.HasPrefix(lower, "oauth") || strings.Contains(lower, "authorization") {
		return true
	}
	switch lower {
	case "key", "sig", "exp", "expires", "expiry", "se", "sp", "st", "sv", "sr", "spr", "sip", "ss", "srt", "skoid", "sktid", "skt", "ske", "sks", "skv":
		return true
	}
	return false
}

// Some URL parsers accept non-canonical decimal, octal, and hexadecimal IPv4 forms. Providers
// must not receive those spellings because they can point to loopback or other private networks.
func isNonCanonicalIPLiteral(host string) bool {
	parts := strings.Split(host, ".")
	if len(parts) == 0 || len(parts) > 4 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		if strings.HasPrefix(part, "0x") {
			if len(part) == 2 || !allBaseDigits(part[2:], 16) {
				return false
			}
			continue
		}
		if !allBaseDigits(part, 10) && !(len(part) > 1 && part[0] == '0' && allBaseDigits(part[1:], 8)) {
			return false
		}
	}
	return true
}

func allBaseDigits(value string, base int) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		switch {
		case char >= '0' && char <= '9':
			if int(char-'0') >= base {
				return false
			}
		case base == 16 && char >= 'a' && char <= 'f':
		case base == 16 && char >= 'A' && char <= 'F':
		default:
			return false
		}
	}
	return true
}

// logSource records which step produced the content. With no fallback configured this is upstream's
// scraper and stays at its log level.
func logSource(pageURL, source, content string) {
	if source == "" {
		source = "none"
	}
	level := slog.LevelInfo
	if len(config.Opts.FetchFallbackChain()) == 0 {
		level = slog.LevelDebug
	}
	slog.Log(context.Background(), level, "Fetch fallback chain",
		slog.String("entry_url", redactedURLForLog(pageURL)),
		slog.String("source", source),
		slog.Int("text_length", TextLength(content)),
	)
}

func redactedURLForLog(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "invalid-url"
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	parsed.User = nil
	return parsed.String()
}
