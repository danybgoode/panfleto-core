// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package processor // import "miniflux.app/v2/internal/reader/processor"

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"miniflux.app/v2/internal/config"
	"miniflux.app/v2/internal/model"
)

func TestProcessEntryWebPageAtURLUsesPublisherRulesAndRestoresEntryIdentity(t *testing.T) {
	t.Setenv("FETCH_FALLBACK_CHAIN", "")
	t.Setenv("FETCHER_ALLOW_PRIVATE_NETWORKS", "1")
	options, err := config.NewConfigParser().ParseEnvironmentVariables()
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	previousOptions := config.Opts
	config.Opts = options
	t.Cleanup(func() { config.Opts = previousOptions })

	storyText := strings.Repeat("Publisher text should be retained when fetching a cited article. ", 20)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "<html><head><title>Publisher story</title></head><body><article><h1>Publisher story</h1><p>%s</p></article></body></html>", storyText)
	}))
	defer server.Close()

	feed := &model.Feed{
		ScraperRules: "#never-match",
		RewriteRules: `remove("p")`,
	}
	originalURL := "https://techmeme.com/261213/p3"
	entry := &model.Entry{
		URL:         originalURL,
		Feed:        feed,
		Content:     "Techmeme summary",
		ReadingTime: 99,
	}
	user := &model.User{ShowReadingTime: true, DefaultReadingSpeed: 200}

	if err := ProcessEntryWebPageAtURL(feed, entry, user, server.URL, false); err != nil {
		t.Fatalf("fetch cited publisher article: %v", err)
	}
	if entry.URL != originalURL {
		t.Fatalf("entry URL changed to %q, want %q", entry.URL, originalURL)
	}
	if entry.Feed != feed {
		t.Fatal("entry feed was not restored after the cited fetch")
	}
	if entry.Content == "" || !strings.Contains(entry.Content, "Publisher text should be retained") {
		t.Fatalf("expected publisher body with feed-specific rewrite rules cleared, got %q", entry.Content)
	}
	if entry.ReadingTime == 0 || entry.ReadingTime == 99 {
		t.Fatalf("expected reading time for cited content, got %d", entry.ReadingTime)
	}

	blockedServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "blocked", http.StatusForbidden)
	}))
	defer blockedServer.Close()
	entry.Content = "Techmeme summary"
	entry.ReadingTime = 99
	if err := ProcessEntryWebPageAtURL(feed, entry, user, blockedServer.URL, false); err == nil {
		t.Fatal("expected a blocked cited publisher request to fail")
	}
	if entry.URL != originalURL || entry.Feed != feed || entry.Content != "Techmeme summary" || entry.ReadingTime != 99 {
		t.Fatalf("failed cited fetch did not restore entry state: url=%q feed=%p content=%q reading_time=%d", entry.URL, entry.Feed, entry.Content, entry.ReadingTime)
	}

	emptyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer emptyServer.Close()
	if err := ProcessEntryWebPageAtURL(feed, entry, user, emptyServer.URL, false); err == nil {
		t.Fatal("expected an empty cited publisher response to be reported as a fetch failure")
	}
	if entry.URL != originalURL || entry.Feed != feed || entry.Content != "Techmeme summary" || entry.ReadingTime != 99 {
		t.Fatalf("empty cited fetch did not restore entry state: url=%q feed=%p content=%q reading_time=%d", entry.URL, entry.Feed, entry.Content, entry.ReadingTime)
	}
}
