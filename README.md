# <img src="docs/assets/headline.svg" alt="DiscSelector-flow" width="620"> <a href="https://gundestrup.github.io/flow/"><img align="right" src="https://gundestrup.github.io/flow/assets/badges/part-of-flow.svg?v=2" alt="Part of Flow software" height="40"></a>

[![CI](https://github.com/gundestrup/DiscSelector-flow/actions/workflows/ci.yml/badge.svg)](https://github.com/gundestrup/DiscSelector-flow/actions/workflows/ci.yml)
[![codecov](https://codecov.io/gh/gundestrup/DiscSelector-flow/branch/main/graph/badge.svg)](https://codecov.io/gh/gundestrup/DiscSelector-flow)
[![Quality Gate Status](https://sonarcloud.io/api/project_badges/measure?project=gundestrup_DiscSelector-flow&metric=alert_status)](https://sonarcloud.io/summary/new_code?id=gundestrup_DiscSelector-flow)
[![Coverage](https://sonarcloud.io/api/project_badges/measure?project=gundestrup_DiscSelector-flow&metric=coverage)](https://sonarcloud.io/summary/new_code?id=gundestrup_DiscSelector-flow)
[![DeepSource](https://app.deepsource.com/gh/gundestrup/DiscSelector-flow.svg/)](https://app.deepsource.com/gh/gundestrup/DiscSelector-flow/)
[![CodeFactor](https://www.codefactor.io/repository/github/gundestrup/discselector-flow/badge)](https://www.codefactor.io/repository/github/gundestrup/discselector-flow)
[![Release](https://img.shields.io/github/v/release/gundestrup/DiscSelector-flow)](https://github.com/gundestrup/DiscSelector-flow/releases/latest)
[![Go 1.27+](https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![Version 0.1.2](https://img.shields.io/badge/version-0.1.2-blue.svg)](CHANGELOG.md)
[![License: AGPL-3.0-or-later](https://img.shields.io/badge/license-AGPL--3.0--or--later-blue.svg)](LICENSE)

A standalone catalog and titlesheet printer for Discgear storage units, made to replace the closed
MyDiscgear / Discware Online site. It runs on your own computer, on Windows, macOS and Linux, and keeps everything in a
folder you choose.

<picture>
  <source srcset="docs/assets/demo/demo.avif" type="image/avif">
  <img src="docs/assets/demo/demo.webp" alt="Importing a list, the storage units, adding a disc, making room, moving a disc, printing a titlesheet, the search, covers, dark mode and the phone file" width="960">
</picture>

| Adding a disc | Titlesheets | Covers and details | On your phone |
| --- | --- | --- | --- |
| ![The window for a new disc](docs/assets/demo/add.webp) | ![A titlesheet](docs/assets/demo/titlesheet.webp) | ![The collection](docs/assets/demo/collection.webp) | ![The phone file](docs/assets/demo/phone.webp) |

The discs and covers in these pictures are made up.

- **Import** the *Disc Library* from MyDiscgear, saved as a web page (`.html`) or printed to a PDF, or any CSV / TSV list. You see the result before anything is stored.
- **Catalog**: storage units A to ZZ, sorting, possible duplicates. The search looks in every field, notes included, ignores accents, and takes `"exact phrases"` and `-words` to leave out.
- **Categories**: the original Discware list, which you can change. A category has its own sub-categories or shares those of another, as Blu-ray does with DVD. The factory defaults can be restored without touching any disc.
- **Your own models**: number of discs, sheet size, columns, one or more pages with or without an overview, frame colour, and a picture (640 × 400 pixels; others are scaled).
- **Move discs** one or several at a time, only ever into empty slots. *Add space* shifts discs left or right to make room, and *the table* holds discs you have taken out until you drag them into a unit.
- **Print titlesheets** for every Discgear model and the MediaRange Selector 100, in several designs, or text only for blank original sheets.
- **Two looks**: *classic*, in the colours and the layout of Discware Online, and *modern*: folders on the left, the collection as a list, cards or covers in the middle, details on the right, with dark mode. Switch at the top right.
- **Covers and descriptions** from TMDB (films and series) and Discogs (music), with a free key of your own. See *Online sources*.
- **For your phone**: one HTML file with all discs and a search, which works without a network.
- **Export** to CSV, which can be imported again, or save a **complete backup** with models, pictures, covers and categories.

## Start

Take the file for your computer from the [latest release](https://github.com/gundestrup/DiscSelector-flow/releases/latest). Nothing has to be installed.

| Computer | File | Start |
| --- | --- | --- |
| Windows | `DiscSelector-windows-amd64.exe` (`arm64` for ARM) | Double-click. If SmartScreen stops it: *More info*, *Run anyway*. |
| Mac | `DiscSelector-macos-arm64.dmg` (`amd64` for Intel) | Double-click, drag `DiscSelector` onto *Applications* and open it there. The first time macOS stops it: *System Settings*, *Privacy & Security*, *Open Anyway*, as in [Apple's guide](https://support.apple.com/en-us/guide/mac-help/mh40617/mac). |
| Linux | `DiscSelector-linux-amd64.tar.gz` (`arm64` for ARM) | Unpack, then run `./DiscSelector` in a terminal. |

The warnings appear because the programs are not signed; that needs paid certificates from Apple and Microsoft.

The page opens by itself. With Chrome, Edge or Brave installed it gets a window of its own, without tabs or an
address bar; otherwise it is a tab in your usual browser (`-tab` asks for that).

To stop the program, choose *Quit* in the menu of the page. There are other ways too:

- On Windows and Linux it stops by itself, 15 seconds after you close the last window or tab with the page.
- On a Mac it is in the menu bar while it runs. Choose *Open DiscSelector* there to get the page back, or *Quit*. If it
  cannot start, it shows the file `DiscSelector.log`, which is next to the list of catalogs (see *Options*).

The first time you **create a catalog** or **open one** you have; after that the last one is opened. Only this computer
can reach the page.

## A catalog is a folder

```text
My discs/
  discs.db          discs, storage units, categories and settings (SQLite)
  models/           your own storage unit models
    shoebox.json    one file for each model
    shoebox.png     its picture, if there is one
  covers/           covers from TMDB and Discogs
```

Copy or move the folder as you like when the program is not running, also to another kind of computer. Another model
can be added by putting its files in `models`. Under *Set up*, *Catalog folder* you can create more catalogs and switch.
*Complete backup* saves the whole folder as a ZIP file: unpack it and open the folder to use it.

Do not open the same catalog on two computers at the same time through a synchronised folder.

## Online sources

Under *Set up*, *Online sources* you enter your own keys:

| Source | For | Key |
| --- | --- | --- |
| [TMDB](https://www.themoviedb.org/) | Films and series | The API key or the API read access token from [your settings](https://www.themoviedb.org/settings/api) |
| [Discogs](https://www.discogs.com/) | Music | A personal access token, or a consumer key and secret, from [your settings](https://www.discogs.com/settings/developers) |

*Look up all* goes through every title that has no information yet and uses a match only when it is clear; you choose
for the others. *Look up* in the window of a disc does the same for one. What you typed yourself is never changed, unless
you tick that the disc should get the title that was found.

Only the titles, artists and years you look up are sent, and only to that source. The keys are kept in
`DiscSelector/keys.json` in your user config folder, readable for you alone, and never in the catalog, a backup or an export.
They can only be entered on `127.0.0.1`.

Both services have terms of use that apply to you as the owner of the key: read them, above all before you share a
backup or a phone file with others. TMDB data may be kept for six months, so older data is removed when a catalog is
opened, and *Look up all* fetches it again.

This product uses the TMDB API but is not endorsed or certified by TMDB. It is not affiliated with, sponsored or
endorsed by Discogs.

## On a phone

*Import / export*, *For your phone* saves `my-discs-<date>.html`. Send it to the phone and open it in the browser there. It
holds the discs, the descriptions and, if you like, small covers. It is a copy to look things up in: make a new one
after changes. The preview of some mail and file apps shows a plain list without the search; choose to open the file in
the browser instead.

## Options

```bash
DiscSelector [options] [catalog folder]
```

Without a folder, the catalog used last is opened. A folder that is new or empty becomes a new catalog.

| Option | Meaning |
| --- | --- |
| `-addr host:port` | Listen somewhere else. The default is `127.0.0.1:8765`, or the next free port up to 8774. There is no login, so keep it on `127.0.0.1` unless you trust the whole network. Folders can only be chosen on `127.0.0.1`. |
| `-tab` | Open a normal browser tab, not a window of its own. |
| `-no-browser` | Do not open the browser. The program then keeps running until you stop it. |
| `-version` | Say which version this is. |

The list of catalogs used before is kept in `DiscSelector/recent.json` in your user config folder
(`~/Library/Application Support` on a Mac, `%AppData%` on Windows, `~/.config` on Linux).

## Build

```bash
./build.sh
```

This makes the files for macOS, Windows and Linux (Intel and ARM) in `dist/`. It only needs Go. The Mac app is made
on a Mac only: it has to be signed, and its menu bar icon needs Apple's C compiler (`xcode-select --install`).

To run it from the source: `go run .`

After changing the logo, `scripts/draw-icons.sh` draws the icons of the programs again. It needs a Mac and
`rsvg-convert` (`brew install librsvg`).

### Pictures

```bash
go run ./cmd/demo
```

This makes the pictures and the animation (WebP and AVIF) in `docs/assets/demo/` when the program has changed since the
last time. `-force` always makes them, and `-check` only says whether they are up to date. It runs the real program with
made-up discs, and needs Chrome, `img2webp` and `ffmpeg` with SVT-AV1 (`brew install webp ffmpeg`).

### Release

1. Put the new number in `VERSION`, and in `CHANGELOG.md` a heading for it with the date: `## [0.1.0] - 2026-12-28`.
   `scripts/release-notes.sh` says whether the two agree. Change the version badge at the top of this file too.
2. Make new pictures: `go run ./cmd/demo -force`. A release with old ones is refused.
3. Commit, wait for the tests, then push a tag with the same number: `git tag v0.1.0 && git push origin v0.1.0`.

GitHub then runs all tests, makes the pictures again, builds the programs and publishes all of it with checksums and
the text from `CHANGELOG.md` (`.github/workflows/release.yml`).

## Printing

Choose the same paper in the print window, no margins, and 100 % / actual size. If the sheet still comes out
slightly wrong, print the test page in the *titlesheet scaling tool* and enter what you measure.

The logo and the address of this program are printed on the frame of the sheet, at the bottom or else at the top, where
the originals have their own print. What does not fit there is printed on the paper outside the sheet. Nothing is added
to text only, which is printed on an original sheet.

The Selector 100FX sheet is 333 × 148 mm. That fits US Legal and A3. On A4 it is split in two parts between two columns.

| Model | Sheet size comes from |
| --- | --- |
| Selector 40, 40H, 50, 50FX, 60, 60H, 80, 80H, 80S, 100, 100FX, 120HD, Browser 100ST, ROMdex 40 and 80, Studio 100, Literature Album 80, 100 and 120, Discus 20 and 40, CD Locker | Coordinates in Discgear's own Discware Lite 1.6 |
| MediaRange Selector 100 (BOX81) | Measured from the blank index card MediaRange offers for download: 252 × 108 mm |
| *Fan-made sheet from r/discgear*, a second choice for Selector 50, 50FX, 80, 80H, 80S, 100 and DiscSelect 80 | Measured from the PDFs by NirnrootSandwich: 99 × 130 mm (50 discs), 198 × 108 mm (80 discs) and 251 × 108 mm (100 discs) |
| Selector 100HD, DiscSelect 80, 100 Auto, Selector 100e and 100e HD, Disc Zen, Eurotops MM331B, Discus 22 | **Estimated** from the closest model. Try on plain paper first. |

The print page shows the size of the chosen sheet, so you can compare it with the old one in your unit.

`internal/sheet/sheets.json` holds the measurements in millimetres. Each frame has the colour of the original.
The frames, designs and icons are drawn anew, and `scripts/draw-boxes.py` makes the drawings of the storage units;
no artwork or logo of Discgear or MediaRange is included.

## Code

How the parts fit together, the data formats and the HTTP API are in [CONTRIBUTING.md](CONTRIBUTING.md).

| Path | Contents |
| --- | --- |
| `main.go`, `app.go`, `browser.go` | Start, port, opening the browser, and running as a Mac app |
| `menubar` | The icon in the menu bar of a Mac |
| `internal/catalog` | Which catalog folder is open, creating and choosing one |
| `internal/store` | One catalog: SQLite database and model files |
| `internal/importer` | Reading and merging files |
| `internal/sheet` | Unit types, sheet geometry and SVG rendering |
| `internal/lookup` | Searching TMDB and Discogs |
| `internal/web` | Local server, JSON API, the phone file and the user interface in `static/` |
| `cmd/demo` | Makes the pictures and the animation above |
| `cmd/icons`, `rsrc_windows_*.syso` | The icon of the Windows programs, and what makes it |
| `packaging` | What goes in the Mac app besides the program |
| `scripts` | Coverage, licence notices, drawings and release notes |
| `AGENTS.md`, `.agents/skills` | What is easy to get wrong, for people and coding agents |
| `e2e` | Tests that click through the real program in Chrome |

| Test | What it does |
| --- | --- |
| `go test ./...` | The program without a browser |
| `node --test internal/web/app_test.mjs` | The interface code without a browser |
| `node --test e2e/click.test.mjs` | Builds the program and uses it with mouse and keyboard in an installed Chrome (or the one in `CHROME`). It fails when one button, field or function of the interface was not used. |
| `scripts/coverage.sh` | All of the above. It fails when one function of the program was never called. |

They need Go, Node 24 and Chrome, but no packages, and they never use the internet: `e2e/sources.mjs` stands in for
TMDB and Discogs. The click tests have a home folder, a port and a browser profile of their own. When a step fails,
`coverage/failed.png` shows the screen. No test can see the menu bar icon or a real browser window: look at those.
GitHub runs the tests on Windows, macOS and Linux (`.github/workflows/ci.yml`), together with `golangci-lint`, the race
detector and a short fuzz test of the importer. CodeQL, Semgrep, Codecov, SonarCloud, DeepSource and CodeFactor run on
the same pushes and pull requests; their settings are in `.github/workflows/`, `sonar-project.properties`,
`.semgrepignore`, `codecov.yml` and `.codefactor.yml`. Those of DeepSource are in its own dashboard.

The interface uses [Bulma](https://bulma.io) and the CSP build of [Alpine.js](https://alpinejs.dev), both MIT licensed.
They are committed in `internal/web/static/vendor/`, so the app works offline and Node is only needed to update them:

```bash
npm ci && sh scripts/vendor-ui.sh && sh scripts/notices.sh
```

`scripts/notices.sh` collects the licence of the program and those of all libraries in `internal/web/static/notices.txt`,
which the help page links to, so every copy of the program carries them.

`logo.svg` is the logo and the icon in the browser tab. `wordmark.svg` is the name: "Disc" in Expanse, "Selector" in
Protomolecule and "-flow" in Orbitron, drawn as shapes by `scripts/draw-headline.py`. `internal/sheet/mark.svg` is the
same for the printed pages. The fonts themselves are not here: they go in `assets/fonts/`, which git ignores.

`index.html` has the markup, `app.js` the one Alpine component, and `app.css` the two looks on top of Bulma's variables.
The CSP build only allows simple expressions in attributes and none on an `<iframe>`; put logic in `app.js`.

## License

Copyright (C) 2026 Svend Gundestrup.

DiscSelector is licensed under the GNU Affero General Public License version 3 or later (`AGPL-3.0-or-later`).
See [LICENSE](LICENSE). It comes without any warranty.

Not covered by that licence:

- The libraries inside the program keep their own licences, listed in [notices.txt](internal/web/static/notices.txt).
- `internal/web/static/tmdb.svg` is the logo of TMDB, unchanged. It belongs to TMDB, which asks programs that use its data to show it.
- `wordmark.svg`, `mark.svg` and `docs/assets/headline.svg` are drawn with the fonts Expanse (Alfareaniy) and Protomolecule (Brian J. Hall),
  which are free for personal and non-commercial use only. Replace them before you use this program commercially.
- Discgear, Discware, Selector and the other product names belong to their owner. They are used here only to say which
  storage units the program works with. This is an independent project, not made or endorsed by Discgear or CD3.
- MediaRange is a name of MediaRange GmbH, used in the same way. The project is not made or endorsed by them, and
  their templates are not included.

The sheet sizes and the first list of categories were read from Discgear's Discware Lite 1.6, so that sheets fit and
imported lists keep their categories. Nothing else of that program is included.
