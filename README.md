# kiterss 🪁

[![Test](https://github.com/ejholmes/kiterss/actions/workflows/test.yml/badge.svg)](https://github.com/ejholmes/kiterss/actions/workflows/test.yml)
[![Build](https://github.com/ejholmes/kiterss/actions/workflows/build.yml/badge.svg)](https://github.com/ejholmes/kiterss/actions/workflows/build.yml)

An agent-first, CLI-driven RSS management tool built in Go.

Designed to be lightweight, fast, and easily scriptable for AI agents and automation.

## Features

- **Agent-First Output**: Clean, predictable JSON output for easy parsing.
- **SQLite Persistence**: Tracks read/unread state in a local SQLite database.
- **Simple Configuration**: Uses a plain-text `urls` file (newsboat-compatible).
- **Fast & Portable**: Compiled Go binary with zero external runtime dependencies (CGO-free SQLite).

## Installation

```bash
go install github.com/nova232-bot/kiterss@latest
```

## Usage

### 1. Configure Feeds
Add your RSS/Atom feed URLs (one per line) to `~/.config/kiterss/urls`:

```bash
echo "https://github.com/openclaw/openclaw/releases.atom" >> ~/.config/kiterss/urls
```

### 2. List Unread Items
Returns a JSON array of all unread items:

```bash
kiterss list
```

### 3. Mark Items as Read
Pass one or more unique item IDs to mark them as read in the database:

```bash
kiterss read <id1> <id2> ...
```

## Internal Details

- **Config File**: `~/.config/kiterss/urls`
- **Database**: `~/.local/share/kiterss/kite.db` (SQLite)

## License

MIT
