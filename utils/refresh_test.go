package utils

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"rss-reader/globals"
	"rss-reader/models"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func localConfig(t *testing.T, config models.Config) models.Config {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	config.Archives = filepath.Join(dir, "archive")
	config.Port = 8080
	config.ReFresh = 1
	data, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"TELEGRAM_TOKEN", "TELEGRAM_API", "TELEGRAM_CHAT_ID", "DINGTALK_WEBHOOK", "DINGTALK_SIGN", "PROXY"} {
		t.Setenv("RSS_READER_"+key, "")
	}
	t.Setenv("RSS_READER_ARCHIVES", config.Archives)
	t.Setenv("RSS_READER_FEISHU_API", config.Notify.FeiShu.API)
	t.Setenv("RSS_READER_CONFIG", path)
	t.Setenv("RSS_READER_PORT", "8080")
	if err := globals.ReloadConfig(); err != nil {
		t.Fatal(err)
	}
	globals.InitNotificationHistory("")
	return globals.GetConfig()
}

func writeFeed(w http.ResponseWriter, base, second string) {
	w.Header().Set("Content-Type", "application/rss+xml")
	fmt.Fprintf(w, `<rss version="2.0"><channel><title>Reader</title><link>%s</link>
 <item><title>pinned</title><link>%s/pin</link></item>
 <item><title>%s</title><link>%s/item</link></item>
 </channel></rss>`, base, base, second, base)
}

func TestPinnedFirstItemDoesNotFreezeEdits(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		title := "first"
		if calls.Add(1) > 1 {
			title = "edited"
		}
		writeFeed(w, "http://"+r.Host, title)
	}))
	defer s.Close()
	c := localConfig(t, models.Config{Values: []string{s.URL}})
	fetchAllFeeds(context.Background(), c)
	before := globals.FeedVersion()
	fetchAllFeeds(context.Background(), c)
	feed, ok := globals.GetFeed(s.URL)
	if !ok || len(feed.Items) != 2 || feed.Items[1].Title != "edited" {
		t.Errorf("missing edit behind pinned article: %+v", feed)
	}
	if globals.FeedVersion() != before+1 {
		t.Error("no update for edited item")
	}
	before = globals.FeedVersion()
	fetchAllFeeds(context.Background(), c)
	if globals.FeedVersion() != before {
		t.Error("unchanged content caused an update")
	}
}

func TestConditionalRefreshRetriesRejectedDeliveryOnce(t *testing.T) {
	var hits, conditional, downloads atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/notice" {
			w.Header().Set("Content-Type", "application/json")
			if hits.Add(1) == 1 {
				fmt.Fprint(w, `{"code":2,"msg":"fixture-private"}`)
			} else {
				fmt.Fprint(w, `{"code":0}`)
			}
			return
		}
		if r.Header.Get("If-None-Match") == `"reader-1"` && r.Header.Get("If-Modified-Since") != "" {
			conditional.Add(1)
			w.WriteHeader(http.StatusNotModified)
			return
		}
		downloads.Add(1)
		w.Header().Set("ETag", `"reader-1"`)
		w.Header().Set("Last-Modified", "Sun, 06 Nov 1994 08:49:37 GMT")
		writeFeed(w, "http://"+r.Host, "release")
	}))
	defer s.Close()
	c := localConfig(t, models.Config{Values: []string{s.URL}, Keywords: []string{"release"}, Notify: models.Notify{FeiShu: models.FeiShu{API: s.URL + "/notice"}}})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for range 3 {
		fetchAllFeeds(ctx, c)
		if err := WaitForNotifications(ctx); err != nil {
			t.Fatal(err)
		}
	}
	rows := globals.NotificationHistory(10)
	if conditional.Load() != 2 || downloads.Load() != 1 || hits.Load() != 2 || len(rows) != 2 || !rows[0].Success || rows[1].Success || strings.Contains(rows[1].Detail, "fixture-private") {
		t.Errorf("304=%d full=%d sent=%d history=%+v", conditional.Load(), downloads.Load(), hits.Load(), rows)
	}
	saved, err := os.ReadFile(c.Archives)
	if err != nil || string(saved) != s.URL+"/item\n" {
		t.Errorf("archive %q %v", saved, err)
	}
}

func TestProviderFailuresDoNotExposeResponses(t *testing.T) {
	for _, body := range []string{`{"ok":false,"description":"fixture-private"}`, `{"errcode":400,"errmsg":"fixture-private"}`, `{"StatusCode":5}`, `{"code":"23"}`} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
		err := requestPost(context.Background(), s.URL, []byte("{}"))
		s.Close()
		if err == nil || strings.Contains(err.Error(), "fixture-private") {
			t.Errorf("provider rejection: %v", err)
		}
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "fixture-private", 500) }))
	defer s.Close()
	if err := requestPost(context.Background(), s.URL, []byte("{}")); err == nil || strings.Contains(err.Error(), "fixture-private") {
		t.Errorf("HTTP error: %v", err)
	}
}

func TestTitleTruncationPreservesUTF8(t *testing.T) {
	got := truncateText(strings.Repeat("汉", 100), 200)
	if !utf8.ValidString(got) || !strings.HasSuffix(got, "…") {
		t.Errorf("invalid UTF-8")
	}
}

func TestPerSourceRulesAndMetrics(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/notice":
			hits.Add(1)
			fmt.Fprint(w, `{"ok":true}`)
		case "/down":
			http.Error(w, "upstream", 503)
		default:
			writeFeed(w, "http://"+r.Host+r.URL.Path, "Release note")
		}
	}))
	defer s.Close()
	urls := []string{s.URL + "/custom", s.URL + "/mute", s.URL + "/other", s.URL + "/down"}
	c := localConfig(t, models.Config{Values: urls, Keywords: []string{"pinned"}, FeedKeywords: map[string][]string{urls[0]: {"release"}, urls[1]: {}}, Notify: models.Notify{FeiShu: models.FeiShu{API: s.URL + "/notice"}}})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for range 4 {
		fetchAllFeeds(ctx, c)
		if err := WaitForNotifications(ctx); err != nil {
			t.Fatal(err)
		}
	}
	rows := globals.NotificationHistory(10)
	if hits.Load() != 2 || len(rows) != 2 {
		t.Fatalf("notice count %d", hits.Load())
	}
	for _, r := range rows {
		if r.Link != urls[0]+"/item" && r.Link != urls[2]+"/pin" {
			t.Fatalf("misrouted %s", r.Link)
		}
	}
	stats := globals.SourceSnapshots(urls)
	if len(stats) != 4 || stats[0].Successes != 4 || stats[3].Attempts != 3 || stats[3].Successes != 0 || stats[3].RetryAt == 0 || stats[0].LastAt == 0 {
		t.Fatalf("stats %+v", stats)
	}
}

func TestNoConfiguredProviderProducesNoFailureHistory(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeFeed(w, "http://"+r.Host, "Release") }))
	defer s.Close()
	c := localConfig(t, models.Config{Values: []string{s.URL}, Keywords: []string{"Release"}})
	fetchAllFeeds(context.Background(), c)
	if err := WaitForNotifications(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(globals.NotificationHistory(5)) != 0 {
		t.Fatal("no channel should not create failed deliveries")
	}
}
