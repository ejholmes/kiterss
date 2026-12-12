# Changelog

All notable changes to this project will be documented in this file.

## [Unreleased]

### Fixed
- `list` exits 1 when any feed fails to fetch, instead of exiting 0 after a warning. Items from feeds that succeeded are still printed. Usage errors exit 2.

### Changed
- `list` JSON output is an object with `items` and `errors`, so each failed feed is visible without parsing stderr
- Redirects from https to plain http are refused and reported as feed failures

## [0.3.1] - 2026-02-20

### Changed
- Move config parsing and path helpers to `internal/config` package

## [0.3.0] - 2026-02-20

### Removed
- `--content` flag from `read` command

## [0.2.1] - 2026-02-20

### Security
- Update golang.org/x/net to fix 7 vulnerabilities (2 high, 5 medium)

## [0.2.0] - 2026-02-20

### Added
- Sort list items by date, newest first
- `version` command to print the current version
- Use cobra for CLI (better help text and argument validation)

## [0.1.1] - 2026-02-20

### Fixed
- Empty list now returns `[]` instead of `null` in JSON output

## [0.1.0] - 2026-02-20

### Added
- Initial release
- `list` command to show unread RSS items as JSON
- `read` command to mark items as read
- `--content` flag to output full item content when marking as read
- SQLite database for tracking read/unread state
- Support for multiple feeds via `~/.config/kiterss/urls`
