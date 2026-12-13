// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api // import "miniflux.app/v2/internal/api"

import (
	"net/http/httptest"
	"testing"

	"miniflux.app/v2/internal/model"
)

func TestIsTechmemeFeed(t *testing.T) {
	for _, tc := range []struct {
		name string
		feed model.Feed
		want bool
	}{
		{name: "Techmeme feed URL", feed: model.Feed{FeedURL: "https://www.techmeme.com/feed.xml"}, want: true},
		{name: "Techmeme trailing dot", feed: model.Feed{SiteURL: "https://techmeme.com./"}, want: true},
		{name: "Techmeme feed site", feed: model.Feed{SiteURL: "https://techmeme.com/"}, want: true},
		{name: "other publication", want: false},
		{name: "non-Techmeme feed", feed: model.Feed{SiteURL: "https://example.org"}, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := isTechmemeFeed(&tc.feed); got != tc.want {
				t.Fatalf("isTechmemeFeed() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestExtractCitedArticleURL(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		title   string
		want    string
	}{
		{name: "first eligible publisher link", content: `<a href="https://x.com/story">social</a><a href="https://www.nytimes.com/story?a=1&amp;b=2#top">article</a><a href="https://example.org/next">next</a>`, want: "https://www.nytimes.com/story?a=1&b=2"},
		{name: "relative link skipped", content: `<a href="/story">relative</a><a href="https://elpais.com/story">article</a>`, want: "https://elpais.com/story"},
		{name: "private IP skipped", content: `<a href="http://127.0.0.1/admin">local</a><a href="https://example.org/story">article</a>`, want: "https://example.org/story"},
		{name: "private IPv6 skipped", content: `<a href="http://[::1]/admin">local</a><a href="https://example.org/story">article</a>`, want: "https://example.org/story"},
		{name: "localhost skipped", content: `<a href="http://service.localhost/admin">local</a><a href="https://example.org/story">article</a>`, want: "https://example.org/story"},
		{name: "localhost trailing dot skipped", content: `<a href="http://localhost./admin">local</a><a href="https://example.org/story">article</a>`, want: "https://example.org/story"},
		{name: "common shorteners social and ad links skipped", content: `<a href="https://buff.ly/short">short</a><a href="https://ow.ly/short">short</a><a href="https://youtube.com/watch?v=1">video</a><a href="https://mastodon.social/@user/1">social</a><a href="https://doubleclick.net/ad">ad</a><a href="https://example.org/story">article</a>`, want: "https://example.org/story"},
		{name: "URL credentials skipped", content: `<a href="https://reader:token@publisher.example/story">private</a><a href="https://example.org/story">article</a>`, want: "https://example.org/story"},
		{name: "title match beats earlier sponsor and homepage links", content: `<a href="https://sponsor.example/ad">Sponsored placement</a><a href="https://publisher.example/">Publisher</a><a href="https://publisher.example/big-story">A detailed headline for the actual article</a>`, title: "A detailed headline for the actual article - Publisher", want: "https://publisher.example/big-story"},
		{name: "no eligible links", content: `<a href="https://t.co/short">short</a><a href="javascript:alert(1)">bad</a>`, want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractCitedArticleURL(tc.content, tc.title); got != tc.want {
				t.Fatalf("extractCitedArticleURL() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestParseFetchContentOptions(t *testing.T) {
	techmemeEntry := model.Entry{
		URL:     "https://techmeme.com/261213/p3",
		Content: `<a href="https://nytimes.com/story">Publisher story</a>`,
	}
	techmemeFeed := model.Feed{SiteURL: "https://techmeme.com/"}
	for _, tc := range []struct {
		name      string
		query     string
		entry     model.Entry
		feed      model.Feed
		want      fetchContentOptions
		wantError bool
	}{
		{name: "default direct scrape", entry: model.Entry{URL: "https://example.org/story"}, feed: model.Feed{SiteURL: "https://example.org"}},
		{name: "forced provider chain", query: "?force_fallback=true", entry: model.Entry{URL: "https://example.org/story"}, feed: model.Feed{SiteURL: "https://example.org"}, want: fetchContentOptions{ForceFallback: true}},
		{name: "cited Techmeme link", query: "?fetch_cited=true&force_fallback=true", entry: techmemeEntry, feed: techmemeFeed, want: fetchContentOptions{CitedURL: "https://nytimes.com/story", ForceFallback: true}},
		{name: "cited source cannot update aggregator", query: "?fetch_cited=true&update_content=true", entry: techmemeEntry, feed: techmemeFeed, wantError: true},
		{name: "cited fetch only accepts Techmeme", query: "?fetch_cited=true", entry: model.Entry{URL: "https://example.org/story", Content: techmemeEntry.Content}, feed: model.Feed{SiteURL: "https://example.org"}, wantError: true},
		{name: "cited fetch needs a publisher link", query: "?fetch_cited=true", entry: model.Entry{URL: techmemeEntry.URL}, feed: techmemeFeed, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/v1/entries/1/fetch-content"+tc.query, nil)
			got, err := parseFetchContentOptions(r, &tc.entry, &tc.feed)
			if tc.wantError {
				if err == nil {
					t.Fatal("expected an invalid fetch-content request to be rejected")
				}
				return
			}
			if err != nil {
				t.Fatalf("parseFetchContentOptions() error = %v", err)
			}
			if got != tc.want {
				t.Fatalf("parseFetchContentOptions() = %+v, want %+v", got, tc.want)
			}
		})
	}
}
