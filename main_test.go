package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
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

	items, errs := app.ListItems([]string{"http://example.com/feed"})
	if len(errs) != 0 {
		t.Fatalf("expected no feed errors, got %v", errs)
	}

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
	items, errs := k.ListItems([]string{"http://example.com/feed"})
	if len(errs) != 0 {
		t.Fatalf("expected no feed errors, got %v", errs)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 unread items, got %d", len(items))
	}

	// Mark item-1 as read
	if err := k.MarkRead([]string{"item-1"}); err != nil {
		t.Fatalf("MarkRead failed: %v", err)
	}

	// Now only item-2 should be unread
	items, errs = k.ListItems([]string{"http://example.com/feed"})
	if len(errs) != 0 {
		t.Fatalf("expected no feed errors, got %v", errs)
	}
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

	var out bytes.Buffer
	k := &KiteRSS{
		DB:      db,
		Fetcher: &MockFeedFetcher{Feeds: map[string]*gofeed.Feed{}},
		Out:     &out,
		ErrOut:  &bytes.Buffer{},
	}

	items, errs := k.ListItems([]string{})

	// Should return empty slice, not nil
	if items == nil {
		t.Fatal("expected empty slice, got nil")
	}
	if errs == nil {
		t.Fatal("expected empty error slice, got nil")
	}

	// JSON should be "[]" not "null"
	encoded, _ := json.Marshal(items)
	if string(encoded) != "[]" {
		t.Errorf("expected JSON '[]', got '%s'", string(encoded))
	}

	path := filepath.Join(t.TempDir(), "urls")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := newRootCmd(k, path)
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	if code := runCommand(cmd, []string{"list"}); code != exitSuccess {
		t.Fatalf("empty list exit %d, want %d; output: %s", code, exitSuccess, out.String())
	}
	if strings.Contains(out.String(), "null") {
		t.Fatalf("expected no null in JSON, got %s", out.String())
	}
	parsed := decodeList(t, out.String())
	if parsed.Items == nil || len(parsed.Items) != 0 {
		t.Fatalf("expected empty items array, got %#v", parsed.Items)
	}
	if parsed.Errors == nil || len(parsed.Errors) != 0 {
		t.Fatalf("expected empty errors array, got %#v", parsed.Errors)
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

	items, errs := k.ListItems([]string{"http://example.com/feed"})
	if len(errs) != 0 {
		t.Fatalf("expected no feed errors, got %v", errs)
	}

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

func TestListMixedFeedsExitFailure(t *testing.T) {
	good := newRSSServer(t, rssDocument("good-item", "Good Post"))
	forbidden := newStatusServer(t, http.StatusForbidden)
	missing := newStatusServer(t, http.StatusNotFound)
	downgradeTarget := newRSSServer(t, rssDocument("downgrade-item", "Should Not Appear"))
	downgrade := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, downgradeTarget.URL, http.StatusFound)
	}))
	t.Cleanup(downgrade.Close)

	// Trust the test certificate so the handshake succeeds and the
	// https→http refusal is what fails the fetch, not TLS verification.
	fetcher := NewHTTPFeedFetcher()
	fetcher.parser.Client.Transport = downgrade.Client().Transport

	db := setupTestDB(t)
	t.Cleanup(func() { db.Close() })
	app := &KiteRSS{DB: db, Fetcher: fetcher}

	code, stdout, stderr := runList(t, app, []string{good.URL, forbidden.URL, missing.URL, downgrade.URL})
	if code != exitFailure {
		t.Fatalf("exit %d, want %d\nstdout: %s\nstderr: %s", code, exitFailure, stdout, stderr)
	}

	if !strings.Contains(stdout, "Good Post") || !strings.Contains(stdout, "good-item") {
		t.Fatalf("successful feed item missing from stdout: %s", stdout)
	}
	if strings.Contains(stdout, "Should Not Appear") || strings.Contains(stdout, "downgrade-item") {
		t.Fatalf("https→http target was fetched; stdout: %s", stdout)
	}

	for _, url := range []string{forbidden.URL, missing.URL, downgrade.URL} {
		if !strings.Contains(stderr, "Error parsing "+url) {
			t.Errorf("stderr missing warning for %s: %s", url, stderr)
		}
	}
	if !strings.Contains(stderr, "403") || !strings.Contains(stderr, "404") {
		t.Errorf("stderr missing HTTP status: %s", stderr)
	}
	if !strings.Contains(stderr, "refusing redirect from https to http") {
		t.Errorf("stderr missing https→http refusal: %s", stderr)
	}

	parsed := decodeList(t, stdout)
	if len(parsed.Items) != 1 || parsed.Items[0].ID != "good-item" {
		t.Fatalf("items = %#v, want only good-item", parsed.Items)
	}
	if len(parsed.Errors) != 3 {
		t.Fatalf("errors = %#v, want 3", parsed.Errors)
	}
	got := map[string]string{}
	for _, fe := range parsed.Errors {
		got[fe.URL] = fe.Error
	}
	if !strings.Contains(got[forbidden.URL], "403") {
		t.Errorf("403 error = %q", got[forbidden.URL])
	}
	if !strings.Contains(got[missing.URL], "404") {
		t.Errorf("404 error = %q", got[missing.URL])
	}
	if !strings.Contains(got[downgrade.URL], "refusing redirect from https to http") {
		t.Errorf("redirect error = %q", got[downgrade.URL])
	}
}

func TestListAllSuccessExitZero(t *testing.T) {
	direct := newRSSServer(t, rssDocument("direct-item", "Direct Post"))
	target := newRSSServer(t, rssDocument("redirect-item", "Redirected Post"))
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	t.Cleanup(redirect.Close)

	db := setupTestDB(t)
	t.Cleanup(func() { db.Close() })
	app := &KiteRSS{DB: db, Fetcher: NewHTTPFeedFetcher()}

	code, stdout, stderr := runList(t, app, []string{direct.URL, redirect.URL})
	if code != exitSuccess {
		t.Fatalf("exit %d, want %d\nstdout: %s\nstderr: %s", code, exitSuccess, stdout, stderr)
	}
	if stderr != "" {
		t.Fatalf("expected no warnings, got %s", stderr)
	}
	if !strings.Contains(stdout, "Direct Post") || !strings.Contains(stdout, "Redirected Post") {
		t.Fatalf("missing successful items: %s", stdout)
	}
	parsed := decodeList(t, stdout)
	if len(parsed.Items) != 2 {
		t.Fatalf("expected 2 items, got %#v", parsed.Items)
	}
	if len(parsed.Errors) != 0 {
		t.Fatalf("expected no errors, got %#v", parsed.Errors)
	}
}

func TestUsageErrorsExit2(t *testing.T) {
	app := &KiteRSS{Out: &bytes.Buffer{}, ErrOut: &bytes.Buffer{}}
	cases := [][]string{
		{"read"},
		{"no-such"},
		{"list", "--bogus"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			cmd := newRootCmd(app, "")
			buf := &bytes.Buffer{}
			cmd.SetOut(buf)
			cmd.SetErr(buf)
			code := runCommand(cmd, args)
			if code != exitUsage {
				t.Fatalf("exit %d, want %d; output: %s", code, exitUsage, buf.String())
			}
		})
	}
}

func runList(t *testing.T, app *KiteRSS, urls []string) (code int, stdout, stderr string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "urls")
	body := strings.Join(urls, "\n") + "\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	app.Out = &out
	app.ErrOut = &errBuf
	cmd := newRootCmd(app, path)
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	code = runCommand(cmd, []string{"list"})
	return code, out.String(), errBuf.String()
}

func decodeList(t *testing.T, stdout string) listResult {
	t.Helper()
	var parsed listResult
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		t.Fatalf("decode list JSON: %v\n%s", err, stdout)
	}
	return parsed
}

func rssDocument(guid, title string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>test</title><item><guid>%s</guid><title>%s</title><link>https://example.com/%s</link></item></channel></rss>`, guid, title, guid)
}

func newRSSServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newStatusServer(t *testing.T, code int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, http.StatusText(code), code)
	}))
	t.Cleanup(srv.Close)
	return srv
}
