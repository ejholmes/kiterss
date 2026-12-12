package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mmcdole/gofeed"
	_ "modernc.org/sqlite"
)

// MockFeedFetcher returns predefined feeds for testing.
type MockFeedFetcher struct {
	Feeds map[string]*gofeed.Feed
}

func (m *MockFeedFetcher) Fetch(url string) (*gofeed.Feed, error) {
	return m.Feeds[url], nil
}

func setupTestDB(t *testing.T) *sql.DB {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS read_items (id TEXT PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestListItems(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	fetcher := &MockFeedFetcher{
		Feeds: map[string]*gofeed.Feed{
			"http://example.com/feed": {
				Items: []*gofeed.Item{
					{GUID: "item-1", Title: "First Post", Link: "http://example.com/1"},
					{GUID: "item-2", Title: "Second Post", Link: "http://example.com/2"},
				},
			},
		},
	}

	app := &KiteRSS{
		DB:      db,
		Fetcher: fetcher,
		Out:     &bytes.Buffer{},
		ErrOut:  &bytes.Buffer{},
	}

	items, _ := app.ListItems([]string{"http://example.com/feed"})

	if len(items) != 2 {
		t.Errorf("expected 2 items, got %d", len(items))
	}

	if items[0].ID != "item-1" && items[1].ID != "item-1" {
		t.Errorf("expected item-1 to be in results")
	}
}

func TestMarkRead(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	fetcher := &MockFeedFetcher{
		Feeds: map[string]*gofeed.Feed{
			"http://example.com/feed": {
				Items: []*gofeed.Item{
					{GUID: "item-1", Title: "First Post", Link: "http://example.com/1"},
					{GUID: "item-2", Title: "Second Post", Link: "http://example.com/2"},
				},
			},
		},
	}

	k := &KiteRSS{
		DB:      db,
		Fetcher: fetcher,
		Out:     &bytes.Buffer{},
		ErrOut:  &bytes.Buffer{},
	}

	// Initially both items are unread
	items, _ := k.ListItems([]string{"http://example.com/feed"})
	if len(items) != 2 {
		t.Fatalf("expected 2 unread items, got %d", len(items))
	}

	// Mark item-1 as read
	if err := k.MarkRead([]string{"item-1"}); err != nil {
		t.Fatalf("MarkRead failed: %v", err)
	}

	// Now only item-2 should be unread
	items, _ = k.ListItems([]string{"http://example.com/feed"})
	if len(items) != 1 {
		t.Fatalf("expected 1 unread item, got %d", len(items))
	}
	if items[0].ID != "item-2" {
		t.Errorf("expected item-2, got %s", items[0].ID)
	}
}

func TestMarkReadIdempotent(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	k := &KiteRSS{
		DB:      db,
		Fetcher: &MockFeedFetcher{},
		Out:     &bytes.Buffer{},
		ErrOut:  &bytes.Buffer{},
	}

	// Mark the same item as read twice - should not error
	if err := k.MarkRead([]string{"item-1"}); err != nil {
		t.Fatalf("first MarkRead failed: %v", err)
	}
	if err := k.MarkRead([]string{"item-1"}); err != nil {
		t.Fatalf("second MarkRead failed: %v", err)
	}
}

func TestListItemsEmptyReturnsArray(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	k := &KiteRSS{
		DB:      db,
		Fetcher: &MockFeedFetcher{Feeds: map[string]*gofeed.Feed{}},
		Out:     &bytes.Buffer{},
		ErrOut:  &bytes.Buffer{},
	}

	items, _ := k.ListItems([]string{})

	// Should return empty slice, not nil
	if items == nil {
		t.Fatal("expected empty slice, got nil")
	}

	// JSON should be "[]" not "null"
	out, _ := json.Marshal(items)
	if string(out) != "[]" {
		t.Errorf("expected JSON '[]', got '%s'", string(out))
	}
}

func TestListItemsSortedByDate(t *testing.T) {
	db := setupTestDB(t)
	defer db.Close()

	oldDate := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	midDate := time.Date(2024, 6, 15, 0, 0, 0, 0, time.UTC)
	newDate := time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC)

	fetcher := &MockFeedFetcher{
		Feeds: map[string]*gofeed.Feed{
			"http://example.com/feed": {
				Items: []*gofeed.Item{
					{GUID: "old", Title: "Old Post", PublishedParsed: &oldDate},
					{GUID: "new", Title: "New Post", PublishedParsed: &newDate},
					{GUID: "mid", Title: "Mid Post", PublishedParsed: &midDate},
				},
			},
		},
	}

	k := &KiteRSS{
		DB:      db,
		Fetcher: fetcher,
		Out:     &bytes.Buffer{},
		ErrOut:  &bytes.Buffer{},
	}

	items, _ := k.ListItems([]string{"http://example.com/feed"})

	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}

	// Should be sorted newest first
	if items[0].ID != "new" {
		t.Errorf("expected first item to be 'new', got '%s'", items[0].ID)
	}
	if items[1].ID != "mid" {
		t.Errorf("expected second item to be 'mid', got '%s'", items[1].ID)
	}
	if items[2].ID != "old" {
		t.Errorf("expected third item to be 'old', got '%s'", items[2].ID)
	}
}

func TestListItemsHangingFeedTimesOut(t *testing.T) {
	const timeout = 200 * time.Millisecond

	// Write response headers, then stall while the client reads the body.
	// Unblock eventually so a missed client timeout fails the test instead of hanging it.
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `<?xml version="1.0"?><rss version="2.0"><channel>`)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	}))
	t.Cleanup(hang.Close)

	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel>
  <title>Good</title>
  <link>http://example.com</link>
  <description>ok</description>
  <item>
    <title>Hello</title>
    <link>http://example.com/1</link>
    <guid>good-1</guid>
  </item>
</channel></rss>`)
	}))
	t.Cleanup(good.Close)

	fetcher := NewHTTPFeedFetcher(timeout)

	start := time.Now()
	_, err := fetcher.Fetch(hang.URL)
	fetchElapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected hanging feed to return an error")
	}
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("expected a timeout error, got %v", err)
	}
	if fetchElapsed < timeout/2 || fetchElapsed > 5*timeout {
		t.Fatalf("hanging fetch took %s, want it near the %s timeout", fetchElapsed, timeout)
	}

	db := setupTestDB(t)
	t.Cleanup(func() { db.Close() })

	var errOut bytes.Buffer
	app := &KiteRSS{
		DB:      db,
		Fetcher: fetcher,
		Out:     &bytes.Buffer{},
		ErrOut:  &errOut,
	}

	start = time.Now()
	items, _ := app.ListItems([]string{hang.URL, good.URL})
	listElapsed := time.Since(start)
	if listElapsed > 5*timeout {
		t.Fatalf("list took %s with a hanging feed; other feeds should still finish near the timeout", listElapsed)
	}
	if len(items) != 1 || items[0].ID != "good-1" {
		t.Fatalf("expected the good feed's item, got %+v", items)
	}
	if !strings.Contains(errOut.String(), "Error parsing "+hang.URL) {
		t.Fatalf("expected the timed-out feed to be reported like any other failure, got %q", errOut.String())
	}
}

func TestListFeedFailureReturnsError(t *testing.T) {
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = io.WriteString(w, `<?xml version="1.0"?><rss version="2.0"><channel><item><guid>good-1</guid><title>Hello</title></item></channel></rss>`)
	}))
	t.Cleanup(good.Close)
	missing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	t.Cleanup(missing.Close)

	path := filepath.Join(t.TempDir(), "urls")
	if err := os.WriteFile(path, []byte(good.URL+"\n"+missing.URL+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	db := setupTestDB(t)
	t.Cleanup(func() { db.Close() })
	var out bytes.Buffer
	app := &KiteRSS{
		DB:      db,
		Fetcher: NewHTTPFeedFetcher(defaultFeedTimeout),
		Out:     &out,
		ErrOut:  &bytes.Buffer{},
	}
	if err := app.List(path); err == nil {
		t.Fatal("expected an error when a feed fails")
	}
	if !strings.Contains(out.String(), "Hello") {
		t.Fatalf("expected the good item on stdout, got %s", out.String())
	}
}
