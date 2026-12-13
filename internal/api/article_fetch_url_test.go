// SPDX-FileCopyrightText: Copyright The Miniflux Authors. All rights reserved.
// SPDX-License-Identifier: Apache-2.0

package api // import "miniflux.app/v2/internal/api"

import (
	"testing"

	"miniflux.app/v2/internal/model"
)

func TestIsTechmemeEntry(t *testing.T) {
	for _, tc := range []struct {
		name  string
		entry model.Entry
		feed  model.Feed
		want  bool
	}{
		{name: "Techmeme entry", entry: model.Entry{URL: "https://www.techmeme.com/260101/p1"}, want: true},
		{name: "Techmeme trailing dot", entry: model.Entry{URL: "https://techmeme.com./260101/p1"}, want: true},
		{name: "Techmeme feed site", feed: model.Feed{SiteURL: "https://techmeme.com/"}, want: true},
		{name: "other publication", entry: model.Entry{URL: "https://nytimes.com/2026/01/01/news.html"}, want: false},
		{name: "localhost is not Techmeme", entry: model.Entry{URL: "http://localhost:8080/"}, want: false},
		{name: "private IP is not Techmeme", entry: model.Entry{URL: "http://192.168.1.5/"}, want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := isTechmemeEntry(&tc.entry, &tc.feed); got != tc.want {
				t.Fatalf("isTechmemeEntry() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestExtractCitedArticleURL(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		want    string
	}{
		{name: "first eligible publisher link", content: `<a href="https://x.com/story">social</a><a href="https://www.nytimes.com/story?a=1&amp;b=2#top">article</a><a href="https://example.org/next">next</a>`, want: "https://www.nytimes.com/story?a=1&b=2"},
		{name: "relative link skipped", content: `<a href="/story">relative</a><a href="https://elpais.com/story">article</a>`, want: "https://elpais.com/story"},
		{name: "private IP skipped", content: `<a href="http://127.0.0.1/admin">local</a><a href="https://example.org/story">article</a>`, want: "https://example.org/story"},
		{name: "private IPv6 skipped", content: `<a href="http://[::1]/admin">local</a><a href="https://example.org/story">article</a>`, want: "https://example.org/story"},
		{name: "localhost skipped", content: `<a href="http://service.localhost/admin">local</a><a href="https://example.org/story">article</a>`, want: "https://example.org/story"},
		{name: "localhost trailing dot skipped", content: `<a href="http://localhost./admin">local</a><a href="https://example.org/story">article</a>`, want: "https://example.org/story"},
		{name: "common shorteners and ad links skipped", content: `<a href="https://buff.ly/short">short</a><a href="https://ow.ly/short">short</a><a href="https://doubleclick.net/ad">ad</a><a href="https://example.org/story">article</a>`, want: "https://example.org/story"},
		{name: "URL credentials skipped", content: `<a href="https://reader:token@publisher.example/story">private</a><a href="https://example.org/story">article</a>`, want: "https://example.org/story"},
		{name: "no eligible links", content: `<a href="https://t.co/short">short</a><a href="javascript:alert(1)">bad</a>`, want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractCitedArticleURL(tc.content); got != tc.want {
				t.Fatalf("extractCitedArticleURL() = %q, want %q", got, tc.want)
			}
		})
	}
}
