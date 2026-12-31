package utils

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"rss-reader/globals"
	"rss-reader/models"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/fsnotify/fsnotify"
	"github.com/mmcdole/gofeed"
)

const (
	feedRequestTimeout   = 20 * time.Second
	maxConcurrentFetches = 8
)

var (
	feedLogger   = NewLogger("FEED")
	refreshFeeds = make(chan struct{}, 1)
)

func escapeMarkdownV2(text string) string {
	replacer := strings.NewReplacer(
		"_", "\\_", "*", "\\*", "[", "\\[", "]", "\\]", "(",
		"\\(", ")", "\\)", "~", "\\~", "`", "\\`", ">",
		"\\>", "#", "\\#", "+", "\\+", "-", "\\-", "=",
		"\\=", "|", "\\|", "{", "\\{", "}", "\\}", ".",
		"\\.", "!", "\\!",
	)
	return replacer.Replace(text)
}

func escapeMarkdownV2URL(rawURL string) string {
	return strings.NewReplacer("\\", "\\\\", ")", "\\)").Replace(rawURL)
}

func TriggerFeedRefresh() {
	select {
	case refreshFeeds <- struct{}{}:
	default:
	}
}

// UpdateFeeds runs one complete fetch cycle at a time. Waiting for all workers
// prevents overlapping cycles and makes the status counters meaningful.
func UpdateFeeds(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			globals.SetNextRefreshTime(time.Time{})
			return
		}
		config := globals.GetConfig()
		fetchAllFeeds(ctx, config)

		refreshAfter := time.Duration(config.ReFresh) * time.Minute
		globals.SetNextRefreshTime(time.Now().Add(refreshAfter))
		timer := time.NewTimer(refreshAfter)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			globals.SetNextRefreshTime(time.Time{})
			return
		case <-timer.C:
		case <-refreshFeeds:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
	}
}

func fetchAllFeeds(ctx context.Context, config models.Config) {
	globals.BeginFetchCycle()
	formattedTime := time.Now().Format("2006-01-02 15:04:05")
	now := time.Now()
	refreshInterval := time.Duration(config.ReFresh) * time.Minute
	var successful int32
	var failed int32
	var skipped int32

	var waitGroup sync.WaitGroup
	semaphore := make(chan struct{}, maxConcurrentFetches)
	for _, feedURL := range config.Values {
		feedURL := feedURL
		// 连续失败的源处于退避期：本轮跳过，减少对不可达主机的无效请求。
		if !globals.ShouldFetch(feedURL, now) {
			atomic.AddInt32(&skipped, 1)
			continue
		}
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			// Bound concurrency so a large subscription list cannot exhaust
			// sockets, memory or the remote servers at once.
			select {
			case semaphore <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-semaphore }()
			started := time.Now()
			feed, cached, err := readSource(ctx, config, feedURL, formattedTime)
			if ctx.Err() != nil {
				return
			}
			globals.RecordSource(feedURL, started, err == nil, cached)
			if err != nil {
				feedLogger.Warn("Failed to fetch feed host=%s, error=%v", endpointForLog(feedURL), networkError(err))
				globals.RecordFetchFailure(feedURL, refreshInterval, time.Now())
				atomic.AddInt32(&failed, 1)
				return
			}
			globals.RecordFetchSuccess(feedURL)
			atomic.AddInt32(&successful, 1)
			notifyCandidates(ctx, config, feedURL, feed)
		}()
	}
	waitGroup.Wait()
	globals.FinishFetchCycle(int(successful), int(failed), int(skipped))
}

// Bound decompressed input even when a server omits Content-Length.
const maxFeedBytes = 32 << 20

func readSource(ctx context.Context, config models.Config, feedURL, formattedTime string) (models.Feed, bool, error) {
	var empty models.Feed
	feedLogger.Info("Start fetching feed host=%s", endpointForLog(feedURL))
	requestContext, cancel := context.WithTimeout(ctx, feedRequestTimeout)
	defer cancel()
	client, err := ClientForProxy(config.Proxy, 0)
	if err != nil {
		return empty, false, err
	}
	req, err := http.NewRequestWithContext(requestContext, http.MethodGet, feedURL, nil)
	if err != nil {
		return empty, false, err
	}
	parser := gofeed.NewParser()
	req.Header.Set("User-Agent", parser.UserAgent)
	old, found := globals.GetFeed(feedURL)
	if old.ETag != "" {
		req.Header.Set("If-None-Match", old.ETag)
	}
	if old.LastModified != "" {
		req.Header.Set("If-Modified-Since", old.LastModified)
	}
	// Validators from one origin should not accompany a cross-origin redirect.
	transport := *client
	transport.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("too many feed redirects")
		}
		if next.URL.Scheme != req.URL.Scheme || !strings.EqualFold(next.URL.Host, req.URL.Host) {
			next.Header.Del("If-None-Match")
			next.Header.Del("If-Modified-Since")
		}
		return nil
	}
	response, err := transport.Do(req)
	if err != nil {
		return empty, false, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotModified && found &&
		(response.Request.Header.Get("If-None-Match") != "" || response.Request.Header.Get("If-Modified-Since") != "") {
		return old, true, nil
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return empty, false, fmt.Errorf("feed HTTP status %d", response.StatusCode)
	}
	if response.ContentLength > maxFeedBytes {
		return empty, false, gofeed.ErrResponseTooLarge
	}
	body := &io.LimitedReader{R: response.Body, N: maxFeedBytes + 1}
	result, err := parser.Parse(body)
	if body.N == 0 {
		return empty, false, gofeed.ErrResponseTooLarge
	}
	if err != nil {
		return empty, false, err
	}
	feed := models.Feed{
		Title: result.Title, Link: result.Link,
		Custom: map[string]string{"lastupdate": formattedTime},
		Items:  make([]models.Item, 0, len(result.Items)),
	}
	if response.Request.URL.Scheme == req.URL.Scheme && strings.EqualFold(response.Request.URL.Host, req.URL.Host) {
		feed.ETag = response.Header.Get("ETag")
		feed.LastModified = response.Header.Get("Last-Modified")
	}
	for _, item := range result.Items {
		if item == nil {
			continue
		}
		feed.Items = append(feed.Items, models.Item{
			Link: item.Link, Title: item.Title, Description: item.Description, Published: item.PublishedParsed,
		})
	}
	globals.SetFeed(feedURL, feed)
	return feed, false, nil
}

// Caching the document is independent from delivery. Re-evaluate the current
// rules on a 304 as well. Reservations skip pending and delivered canonical URLs.
func notifyCandidates(ctx context.Context, config models.Config, feedURL string, feed models.Feed) {
	terms := config.KeywordsFor(feedURL)
	if len(terms) == 0 || !anyChannel(config.Notify) {
		return
	}
	for _, item := range feed.Items {
		if ctx.Err() != nil {
			return
		}
		if Matches(item.Title, terms) {
			checkAndNotify(ctx, config, feed.Title, &gofeed.Item{Title: item.Title, Link: item.Link, PublishedParsed: item.Published})
		}
	}
}

func GetFeeds() []models.Feed {
	config := globals.GetConfig()
	return globals.GetFeeds(config.Values)
}

// WatchConfigFileChanges watches the containing directory so editors that
// replace config.json via rename still trigger a reload.
func WatchConfigFileChanges(ctx context.Context, filePath string) {
	absolutePath, err := filepath.Abs(filePath)
	if err != nil {
		NewLogger("SYSTEM").Error("Cannot resolve config path: %v", err)
		return
	}

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		NewLogger("SYSTEM").Error("File watcher setup failed: %v", err)
		return
	}
	defer watcher.Close()

	if err := watcher.Add(filepath.Dir(absolutePath)); err != nil {
		NewLogger("SYSTEM").Error("File watcher error: %v", err)
		return
	}

	reload := make(chan struct{}, 1)
	var debounceTimer *time.Timer
	defer func() {
		if debounceTimer != nil {
			debounceTimer.Stop()
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			eventPath, pathErr := filepath.Abs(event.Name)
			if pathErr != nil || !strings.EqualFold(eventPath, absolutePath) {
				continue
			}
			if event.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename) == 0 {
				continue
			}
			if debounceTimer != nil {
				debounceTimer.Stop()
			}
			debounceTimer = time.AfterFunc(300*time.Millisecond, func() {
				select {
				case reload <- struct{}{}:
				default:
				}
			})

		case <-reload:
			if err := globals.ReloadConfig(); err != nil {
				NewLogger("SYSTEM").Error("Config reload rejected: %v", err)
				continue
			}
			System("配置已重新加载")
			TriggerFeedRefresh()

		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			NewLogger("SYSTEM").Error("File watcher error: %v", err)
		}
	}
}

func checkAndNotify(ctx context.Context, config models.Config, feedName string, item *gofeed.Item) {
	link := canonicalLink(item.Link)
	if link == "" || !globals.ReserveLink(link) {
		return
	}

	title := escapeMarkdownV2(item.Title)
	source := escapeMarkdownV2(feedName)
	publishTime := item.PublishedParsed
	if publishTime == nil {
		now := time.Now()
		publishTime = &now
	}
	timeString := escapeMarkdownV2(publishTime.Format("2006-01-02 15:04"))
	content := fmt.Sprintf(
		"*%s*\n\n*来源*：%s\n*时间*：%s\n[点击阅读原文](%s)",
		title,
		source,
		timeString,
		escapeMarkdownV2URL(item.Link),
	)

	feedTitle := strings.TrimSpace(feedName)
	if feedTitle == "" {
		feedTitle = endpointForLog(item.Link)
	}

	if !dispatchNotification(ctx, func(ctx context.Context) {
		notifyResult := Notify(ctx, Message{
			Routes:   []string{FeiShuRoute, TelegramRoute, DingtalkRoute},
			Content:  content,
			FeedItem: *item,
		})
		globals.AppendNotification(globals.NotificationRecord{
			Time:    time.Now(),
			Feed:    feedTitle,
			Title:   truncateText(item.Title, 200),
			Link:    link,
			Success: notifyResult.Sent > 0,
			Detail:  truncateText(errorText(notifyResult.Err), 400),
		})
		if notifyResult.Sent == 0 {
			globals.ReleaseLink(link)
			if notifyResult.Err != nil {
				notifyLogger.Error("Notification failed for host=%s: %v", endpointForLog(link), notifyResult.Err)
			}
			return
		}
		if notifyResult.Err != nil {
			notifyLogger.Warn("Notification partially failed for host=%s: %v", endpointForLog(link), notifyResult.Err)
		}
		if err := globals.CommitLink(config.Archives, link); err != nil {
			notifyLogger.Error("Cannot persist delivered link for host=%s: %v", endpointForLog(link), err)
		}
	}) {
		globals.ReleaseLink(link)
	}
}

// truncateText 限制历史记录字段的长度，避免异常超长的标题或错误信息撑爆内存与日志文件。
func truncateText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit] + "…"
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func canonicalLink(link string) string {
	link = strings.TrimSpace(link)
	if fragment := strings.IndexByte(link, '#'); fragment >= 0 {
		link = link[:fragment]
	}
	return link
}
