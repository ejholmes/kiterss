# KiteRSS

A simple CLI RSS reader that tracks read/unread items.

## Build

```bash
go build -o kiterss .
```

## Test

```bash
go test -v ./...
```

## Usage

```bash
# List unread items
./kiterss list

# Mark items as read
./kiterss read <id>...

# Mark items as read and output content
./kiterss read --content <id>...
```

## Configuration

Feed URLs are stored in `~/.config/kiterss/urls` (one URL per line).

Read item IDs are stored in a SQLite database at `~/.local/share/kiterss/kite.db`.

## Architecture

- `KiteRSS` struct holds dependencies (DB, FeedFetcher, output writers)
- `FeedFetcher` interface abstracts feed fetching for testability
- `MockFeedFetcher` in tests allows testing without HTTP calls
