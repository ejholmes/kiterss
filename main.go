package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/ejholmes/kiterss/internal/config"
	"github.com/mmcdole/gofeed"
	"github.com/spf13/cobra"
	_ "modernc.org/sqlite"
)

const (
	exitSuccess = 0
	exitFailure = 1 // runtime failure, including any feed that failed during list
	exitUsage   = 2 // unknown command or invalid arguments
)

// Version is set at build time via ldflags.
var Version = "dev"

type Item struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Link        string    `json:"link"`
	Date        string    `json:"date"`
	DateParsed  time.Time `json:"-"` // Used for sorting, not serialized
	Description string    `json:"description,omitempty"`
	Content     string    `json:"content,omitempty"`
	Source      string    `json:"source"`
}

// feedError is a per-feed fetch failure included in list's JSON output.
type feedError struct {
	URL   string `json:"url"`
	Error string `json:"error"`
}

type listResult struct {
	Items  []Item      `json:"items"`
	Errors []feedError `json:"errors"`
}

// exitError is a runtime failure with a process exit code.
// Errors that are not exitError are usage errors (exit 2).
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string { return e.err.Error() }
func (e *exitError) Unwrap() error { return e.err }

func exitCode(err error) int {
	if err == nil {
		return exitSuccess
	}
	var ee *exitError
	if errors.As(err, &ee) {
		return ee.code
	}
	return exitUsage
}

// FeedFetcher abstracts feed fetching for testability.
type FeedFetcher interface {
	Fetch(url string) (*gofeed.Feed, error)
}

// HTTPFeedFetcher fetches feeds over HTTP.
type HTTPFeedFetcher struct {
	parser *gofeed.Parser
}

func NewHTTPFeedFetcher() *HTTPFeedFetcher {
	parser := gofeed.NewParser()
	// gofeed's default client follows an https→http redirect. Refuse the
	// downgrade so it is reported as a fetch failure. Preserve the standard
	// cap of 10 redirects, which CheckRedirect replaces when set.
	parser.Client = &http.Client{CheckRedirect: refuseHTTPSToHTTPRedirect}
	return &HTTPFeedFetcher{parser: parser}
}

func refuseHTTPSToHTTPRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if len(via) > 0 && via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme == "http" {
		return errors.New("refusing redirect from https to http")
	}
	return nil
}

func (f *HTTPFeedFetcher) Fetch(url string) (*gofeed.Feed, error) {
	return f.parser.ParseURL(url)
}

// KiteRSS holds dependencies for the application.
type KiteRSS struct {
	DB      *sql.DB
	Fetcher FeedFetcher
	Out     io.Writer
	ErrOut  io.Writer
}

func main() {
	if err := config.EnsureDirs(); err != nil {
		log.Fatal(err)
	}

	configPath, err := config.ConfigPath()
	if err != nil {
		log.Fatal(err)
	}

	dbPath, err := config.DBPath()
	if err != nil {
		log.Fatal(err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS read_items (id TEXT PRIMARY KEY)"); err != nil {
		log.Fatal(err)
	}

	app := &KiteRSS{
		DB:      db,
		Fetcher: NewHTTPFeedFetcher(),
		Out:     os.Stdout,
		ErrOut:  os.Stderr,
	}

	code := runCommand(newRootCmd(app, configPath), nil)
	if code != exitSuccess {
		os.Exit(code)
	}
}

func newRootCmd(app *KiteRSS, configPath string) *cobra.Command {
	rootCmd := &cobra.Command{
		Use:   "kiterss",
		Short: "A simple CLI RSS reader",
		Long: `A simple CLI RSS reader.

Exit status:
  0  success
  1  runtime error, including any feed that fails to fetch during list
  2  usage error (unknown command or invalid arguments)`,
	}

	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List unread items",
		Long: `List unread items from configured feeds as JSON.

Feeds that succeed are still included when other feeds fail. Each failed
feed prints a warning on stderr and is recorded in the JSON "errors" array.
A redirect from https to plain http is refused and counts as a feed failure.

Exit status is 0 when every feed is fetched, 1 when any feed fails, and 2
for a usage error.`,
		// A feed failure is not a usage error; don't print the usage text.
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return app.List(configPath)
		},
	}

	readCmd := &cobra.Command{
		Use:   "read <id>...",
		Short: "Mark items as read",
		Args:  cobra.MinimumNArgs(1),
		Run: func(cmd *cobra.Command, args []string) {
			if err := app.MarkRead(args); err != nil {
				log.Fatal(err)
			}
			fmt.Fprintf(app.Out, "Marked %d items as read.\n", len(args))
		},
	}

	versionCmd := &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Println(Version)
		},
	}

	rootCmd.AddCommand(listCmd, readCmd, versionCmd)
	return rootCmd
}

// runCommand executes root. args nil uses os.Args, which is what main passes.
func runCommand(root *cobra.Command, args []string) int {
	if args != nil {
		root.SetArgs(args)
	}
	return exitCode(root.Execute())
}

// List fetches all feeds and prints unread items.
// It returns an error when any feed fails to fetch, after printing items
// from feeds that succeeded.
func (k *KiteRSS) List(configPath string) error {
	cfg, err := config.Parse(configPath)
	if err != nil {
		return &exitError{code: exitFailure, err: err}
	}
	items, feedErrs := k.ListItems(cfg.URLs)
	if items == nil {
		items = []Item{}
	}
	if feedErrs == nil {
		feedErrs = []feedError{}
	}
	enc := json.NewEncoder(k.Out)
	enc.SetIndent("", "  ")
	if err := enc.Encode(listResult{Items: items, Errors: feedErrs}); err != nil {
		return &exitError{code: exitFailure, err: err}
	}
	if len(feedErrs) > 0 {
		return &exitError{code: exitFailure, err: fmt.Errorf("%d feed(s) failed to fetch", len(feedErrs))}
	}
	return nil
}

// ListItems fetches feeds from the given URLs and returns unread items
// plus one error entry for each feed that could not be fetched.
func (k *KiteRSS) ListItems(urls []string) ([]Item, []feedError) {
	allItems := []Item{}
	feedErrs := []feedError{}
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, url := range urls {
		wg.Add(1)
		go func(url string) {
			defer wg.Done()
			feed, err := k.Fetcher.Fetch(url)
			if err != nil {
				fmt.Fprintf(k.ErrOut, "Error parsing %s: %v\n", url, err)
				mu.Lock()
				feedErrs = append(feedErrs, feedError{URL: url, Error: err.Error()})
				mu.Unlock()
				return
			}
			for _, item := range feed.Items {
				id := item.GUID
				if id == "" {
					id = item.Link
				}
				if !k.isRead(id) {
					var dateParsed time.Time
					if item.PublishedParsed != nil {
						dateParsed = *item.PublishedParsed
					}
					mu.Lock()
					allItems = append(allItems, Item{
						ID:         id,
						Title:      item.Title,
						Link:       item.Link,
						Date:       item.Published,
						DateParsed: dateParsed,
						Source:     url,
					})
					mu.Unlock()
				}
			}
		}(url)
	}
	wg.Wait()

	// Sort by date, newest first
	sort.Slice(allItems, func(i, j int) bool {
		return allItems[i].DateParsed.After(allItems[j].DateParsed)
	})
	sort.Slice(feedErrs, func(i, j int) bool {
		return feedErrs[i].URL < feedErrs[j].URL
	})

	return allItems, feedErrs
}

func (k *KiteRSS) isRead(id string) bool {
	var exists bool
	_ = k.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM read_items WHERE id = ?)", id).Scan(&exists)
	return exists
}

// MarkRead marks the given IDs as read in the database.
func (k *KiteRSS) MarkRead(ids []string) error {
	stmt, err := k.DB.Prepare("INSERT OR IGNORE INTO read_items (id) VALUES (?)")
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, id := range ids {
		if _, err := stmt.Exec(id); err != nil {
			return err
		}
	}
	return nil
}
