# Changelog

All notable changes to this project will be documented in this file.

## [Unreleased]

### Added
- Sort list items by date, newest first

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
