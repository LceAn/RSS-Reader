package main

import (
	"net/http"
	"net/http/httptest"
	"rss-reader/globals"
	"rss-reader/models"
	"strings"
	"testing"
)

func TestSourcePreferencesPrivateAndBackwardCompatible(t *testing.T) {
	path := writeAdminTestConfig(t)
	t.Setenv("RSS_READER_CONFIG", path)
	if err := globals.ReloadConfig(); err != nil {
		t.Fatal(err)
	}
	srv, err := newAdminService(testAdminPassword)
	if err != nil {
		t.Fatal(err)
	}
	cookie, csrf := loginForTest(t, srv)
	c, tag, _ := getEditableConfigForTest(t, srv, cookie)
	url, muted := "https://example.org/one?private=fixture", "https://example.org/two"
	c.Feeds = []string{url, muted}
	c.Keywords = []string{"global"}
	c.FeedKeywords = map[string][]string{url: {" unique-term ", "UNIQUE-TERM"}, muted: {}}
	if w := putEditableConfigForTest(t, srv, cookie, csrf, tag, c); w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}
	c, tag, _ = getEditableConfigForTest(t, srv, cookie)
	if len(c.FeedKeywords[url]) != 1 || c.FeedKeywords[url][0] != "unique-term" || c.FeedKeywords[muted] == nil {
		t.Fatalf("rules %+v", c.FeedKeywords)
	}
	clone := globals.GetConfig()
	clone.FeedKeywords[url][0] = "mutated"
	if globals.GetConfig().FeedKeywords[url][0] != "unique-term" {
		t.Fatal("shared rule")
	}
	w := httptest.NewRecorder()
	configHandler(w, httptest.NewRequest("GET", "/api/config", nil))
	if strings.Contains(w.Body.String(), "unique-term") || strings.Contains(w.Body.String(), "private=fixture") {
		t.Fatal("private preferences in public config")
	}
	c.FeedKeywords = nil
	c.Feeds = []string{url}
	if w := putEditableConfigForTest(t, srv, cookie, csrf, tag, c); w.Code != 200 {
		t.Fatalf("legacy save %d", w.Code)
	}
	stored, err := models.ParseConfFile(path)
	if err != nil || len(stored.FeedKeywords) != 1 || len(stored.FeedKeywords[url]) != 1 {
		t.Fatalf("legacy save lost rules %v", err)
	}
	c, tag, _ = getEditableConfigForTest(t, srv, cookie)
	c.FeedKeywords = map[string][]string{url: {strings.Repeat("x", 129)}}
	if w := putEditableConfigForTest(t, srv, cookie, csrf, tag, c); w.Code != 400 {
		t.Fatalf("invalid rule: %d", w.Code)
	}
	c.FeedKeywords = map[string][]string{}
	if w := putEditableConfigForTest(t, srv, cookie, csrf, tag, c); w.Code != 200 || len(globals.GetConfig().FeedKeywords) != 0 {
		t.Fatal("explicit reset failed")
	}
}
