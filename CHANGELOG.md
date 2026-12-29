# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.2] - 2026-12-29

The program works as before. This version tidies the code behind it.

### Changed

- The longest functions, for titlesheets, imports, categories and looking up
  titles, are split into smaller steps with the same results.
- DeepSource is set up in its dashboard, so its configuration file is gone.

### Fixed

- The click tests wait for the page to be redrawn and for a slow save to
  finish, so a busy computer is less likely to make them fail.

## [0.1.1] - 2026-12-29

### Added

- Checks for security and code quality in CI: CodeQL, Semgrep, SonarCloud,
  Codecov, DeepSource and CodeFactor, with badges in the README.

### Fixed

- Headings and form labels on the page now have text that a screen reader can
  read, and fields in repeated rows are tied to their labels.
- The phone file names its own script and style by hash, so its content
  security policy no longer allows other inline code.
- Settings changed in quick succession are saved in order, so the last change
  is the one that is kept.

### Security

- Titlesheet and error pages are rendered with Go's HTML templates, and image
  responses no longer write directly to the HTTP response writer.
- The phone file's write, browser and demo commands, the fixed-seed star
  pattern and the Mac app plist carry Semgrep annotations explaining why the
  flagged pattern is intentional.

## [0.1.0] - 2026-12-28

The first version.

### Added

- Import of the *Disc Library* from MyDiscgear or Discware Online, saved as a
  web page or printed to a PDF, and of any CSV or TSV list. The result is shown
  before anything is stored.
- A catalog in a folder of your choice: one SQLite database, your own models,
  and covers. Several catalogs, and a complete backup as a ZIP file.
- Storage units A to ZZ for every Discgear model and the MediaRange Selector 100
  (BOX81), and models of your own with their size, columns, pages, colour and
  picture.
- Moving discs one or several at a time, only into empty slots, with *add space*
  and *the table* to make room.
- Titlesheets for every model in several designs, with a paper choice, a scaling
  tool, and text only for blank original sheets. The logo and the address of
  the program are on the frame, or on the paper where the frame has no room.
- The original categories, which can be changed and restored.
- A search in every field, sorting, and a list of possible duplicates.
- Two looks: *classic*, in the colours of Discware Online, and *modern*, with
  folders, covers, details and dark mode.
- Covers and descriptions from TMDB and Discogs, with a key of your own.
- One HTML file with all discs and a search for your phone, and export to CSV.
- Pictures and an animation of the program, made from the program itself.
- Programs for Windows, macOS and Linux, for Intel and ARM: an app in a disk image
  for macOS, and the logo as the icon of the Mac app and the Windows programs.
- The *Part of Flow software* badge under the logo.
- On a Mac, an icon in the menu bar to open the page and to quit.
- The page opens in a window of its own with Chrome, Edge or Brave. On Windows
  and Linux, closing it stops the program.

### Known limits

- The programs are not signed, so Windows and macOS warn before the first start.
  On a Mac, see [how to open the app anyway](https://support.apple.com/en-us/guide/mac-help/mh40617/mac).
- The sheet sizes of Selector 100HD, DiscSelect 80, 100 Auto, Selector 100e and
  100e HD, Disc Zen, Eurotops MM331B and Discus 22 are estimated.

[Unreleased]: https://github.com/gundestrup/DiscSelector-flow/compare/v0.1.2...HEAD
[0.1.2]: https://github.com/gundestrup/DiscSelector-flow/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/gundestrup/DiscSelector-flow/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/gundestrup/DiscSelector-flow/releases/tag/v0.1.0
