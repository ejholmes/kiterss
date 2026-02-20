package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/mmcdole/gofeed"
	_ "modernc.org/sqlite"
)

type Item struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Link        string `json:"link"`
	Date        string `json:"date"`
	Description string `json:"description,omitempty"`
	Content     string `json:"content,omitempty"`
	Source      string `json:"source"`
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
	return &HTTPFeedFetcher{parser: gofeed.NewParser()}
}

func (f *HTTPFeedFetcher) Fetch(url string) (*gofeed.Feed, error) {
	return f.parser.ParseURL(url)
}

// App holds dependencies for the application.
type App struct {
	DB      *sql.DB
	Fetcher FeedFetcher
	Out     io.Writer
	ErrOut  io.Writer
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}

	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}

	configPath := filepath.Join(home, ".config", "kiterss", "urls")
	dbPath := filepath.Join(home, ".local", "share", "kiterss", "kite.db")

	os.MkdirAll(filepath.Dir(configPath), 0755)
	os.MkdirAll(filepath.Dir(dbPath), 0755)

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS read_items (id TEXT PRIMARY KEY)"); err != nil {
		log.Fatal(err)
	}

	app := &App{
		DB:      db,
		Fetcher: NewHTTPFeedFetcher(),
		Out:     os.Stdout,
		ErrOut:  os.Stderr,
	}

	cmd := os.Args[1]
	switch cmd {
	case "list":
		app.List(configPath)
	case "read":
		readCmd := flag.NewFlagSet("read", flag.ExitOnError)
		showContent := readCmd.Bool("content", false, "Output item content as JSON")
		readCmd.Parse(os.Args[2:])

		ids := readCmd.Args()
		if len(ids) == 0 {
			fmt.Println("Usage: kiterss read [--content] <id>...")
			os.Exit(1)
		}
		app.ReadAndMark(configPath, ids, *showContent)
	default:
		usage()
	}
}

func usage() {
	fmt.Println("Usage: kiterss [list | read [--content] <id>...]")
	os.Exit(1)
}

// List fetches all feeds and returns unread items.
func (a *App) List(configPath string) {
	urls, err := readConfig(configPath)
	if err != nil {
		log.Fatal(err)
	}
	items := a.ListItems(urls)
	enc := json.NewEncoder(a.Out)
	enc.SetIndent("", "  ")
	enc.Encode(items)
}

// ListItems fetches feeds from the given URLs and returns unread items.
func (a *App) ListItems(urls []string) []Item {
	var allItems []Item
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, url := range urls {
		wg.Add(1)
		go func(url string) {
			defer wg.Done()
			feed, err := a.Fetcher.Fetch(url)
			if err != nil {
				fmt.Fprintf(a.ErrOut, "Error parsing %s: %v\n", url, err)
				return
			}
			for _, item := range feed.Items {
				id := item.GUID
				if id == "" {
					id = item.Link
				}
				if !a.isRead(id) {
					mu.Lock()
					allItems = append(allItems, Item{
						ID:     id,
						Title:  item.Title,
						Link:   item.Link,
						Date:   item.Published,
						Source: url,
					})
					mu.Unlock()
				}
			}
		}(url)
	}
	wg.Wait()
	return allItems
}

func (a *App) isRead(id string) bool {
	var exists bool
	_ = a.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM read_items WHERE id = ?)", id).Scan(&exists)
	return exists
}

// ReadAndMark marks the given IDs as read, optionally outputting their content.
func (a *App) ReadAndMark(configPath string, targetIds []string, showContent bool) {
	stmt, err := a.DB.Prepare("INSERT OR IGNORE INTO read_items (id) VALUES (?)")
	if err != nil {
		log.Fatal(err)
	}
	defer stmt.Close()

	targetSet := make(map[string]bool)
	for _, id := range targetIds {
		targetSet[id] = true
		if _, err := stmt.Exec(id); err != nil {
			fmt.Fprintf(a.ErrOut, "Error marking %s as read: %v\n", id, err)
		}
	}

	if !showContent {
		fmt.Fprintf(a.Out, "Marked %d items as read.\n", len(targetIds))
		return
	}

	urls, _ := readConfig(configPath)
	var foundItems []Item
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, url := range urls {
		wg.Add(1)
		go func(url string) {
			defer wg.Done()
			feed, err := a.Fetcher.Fetch(url)
			if err != nil {
				return
			}
			for _, item := range feed.Items {
				id := item.GUID
				if id == "" {
					id = item.Link
				}
				if targetSet[id] {
					mu.Lock()
					foundItems = append(foundItems, Item{
						ID:          id,
						Title:       item.Title,
						Link:        item.Link,
						Date:        item.Published,
						Description: item.Description,
						Content:     item.Content,
						Source:      url,
					})
					mu.Unlock()
				}
			}
		}(url)
	}
	wg.Wait()

	enc := json.NewEncoder(a.Out)
	enc.SetIndent("", "  ")
	enc.Encode(foundItems)
}

func readConfig(path string) ([]string, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	defer file.Close()
	var urls []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			urls = append(urls, line)
		}
	}
	return urls, scanner.Err()
}
