package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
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

	items := app.ListItems([]string{"http://example.com/feed"})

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
	items := k.ListItems([]string{"http://example.com/feed"})
	if len(items) != 2 {
		t.Fatalf("expected 2 unread items, got %d", len(items))
	}

	// Mark item-1 as read
	if err := k.MarkRead([]string{"item-1"}); err != nil {
		t.Fatalf("MarkRead failed: %v", err)
	}

	// Now only item-2 should be unread
	items = k.ListItems([]string{"http://example.com/feed"})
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

	items := k.ListItems([]string{})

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

	items := k.ListItems([]string{"http://example.com/feed"})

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
