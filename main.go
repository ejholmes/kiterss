package main

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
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

	cmd := os.Args[1]
	switch cmd {
	case "list":
		listUnread(db, configPath)
	case "read":
		readCmd := flag.NewFlagSet("read", flag.ExitOnError)
		showContent := readCmd.Bool("content", false, "Output item content as JSON")
		readCmd.Parse(os.Args[2:])

		ids := readCmd.Args()
		if len(ids) == 0 {
			fmt.Println("Usage: kiterss read [--content] <id>...")
			os.Exit(1)
		}
		readAndMarkItems(db, configPath, ids, *showContent)
	default:
		usage()
	}
}

func usage() {
	fmt.Println("Usage: kiterss [list | read [--content] <id>...]")
	os.Exit(1)
}

func listUnread(db *sql.DB, configPath string) {
	urls, err := readConfig(configPath)
	if err != nil {
		log.Fatal(err)
	}

	fp := gofeed.NewParser()
	var allItems []Item
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, url := range urls {
		wg.Add(1)
		go func(url string) {
			defer wg.Done()
			feed, err := fp.ParseURL(url)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error parsing %s: %v\n", url, err)
				return
			}
			for _, item := range feed.Items {
				id := item.GUID
				if id == "" {
					id = item.Link
				}
				if !isRead(db, id) {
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
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	enc.Encode(allItems)
}

func isRead(db *sql.DB, id string) bool {
	var exists bool
	_ = db.QueryRow("SELECT EXISTS(SELECT 1 FROM read_items WHERE id = ?)", id).Scan(&exists)
	return exists
}

func readAndMarkItems(db *sql.DB, configPath string, targetIds []string, showContent bool) {
	stmt, err := db.Prepare("INSERT OR IGNORE INTO read_items (id) VALUES (?)")
	if err != nil {
		log.Fatal(err)
	}
	defer stmt.Close()

	targetSet := make(map[string]bool)
	for _, id := range targetIds {
		targetSet[id] = true
		if _, err := stmt.Exec(id); err != nil {
			fmt.Fprintf(os.Stderr, "Error marking %s as read: %v\n", id, err)
		}
	}

	if !showContent {
		fmt.Printf("Marked %d items as read.\n", len(targetIds))
		return
	}

	urls, _ := readConfig(configPath)
	fp := gofeed.NewParser()
	var foundItems []Item
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, url := range urls {
		wg.Add(1)
		go func(url string) {
			defer wg.Done()
			feed, err := fp.ParseURL(url)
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

	enc := json.NewEncoder(os.Stdout)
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
