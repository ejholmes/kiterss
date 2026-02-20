# KiteRSS

A simple CLI RSS reader that tracks read/unread items.

## Build

```bash
go build -o kiterss .

# With version injection
go build -ldflags="-X 'main.Version=v0.2.0'" -o kiterss .
```

## Test

```bash
go test -v ./...
```

## Usage

```bash
# List unread items (sorted by date, newest first)
./kiterss list

# Mark items as read
./kiterss read <id>...

# Mark items as read and output content
./kiterss read --content <id>...

# Print version
./kiterss version
```

## Configuration

Feed URLs are stored in `~/.config/kiterss/urls` (one URL per line).

Read item IDs are stored in a SQLite database at `~/.local/share/kiterss/kite.db`.

## Release

To cut a new release:

1. Update `CHANGELOG.md` to move unreleased changes to the new version
2. Commit the changelog update
3. Tag and push:

```bash
git tag v0.x.x
git push origin v0.x.x
```

The build workflow will automatically create a GitHub release with binaries for linux/darwin/windows on amd64/arm64.

## Architecture

- `KiteRSS` struct holds dependencies (DB, FeedFetcher, output writers)
- `FeedFetcher` interface abstracts feed fetching for testability
- `MockFeedFetcher` in tests allows testing without HTTP calls
