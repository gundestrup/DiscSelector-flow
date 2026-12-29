# Contributing

The [README](README.md) says what the program does, where the code is and how to
build and release it. This file says how the parts fit together.

## What you need

- Go 1.27.5 or later (see `go.mod`). SQLite is pure Go. Only the menu bar icon of
  the Mac app (`menubar`) needs a C compiler; without one everything else still
  builds.
- Node 24 and Chrome for the interface tests. No npm packages are needed for them.
- [golangci-lint](https://golangci-lint.run) 2.16.0, the version CI uses.
- `ffmpeg` with SVT-AV1 and `img2webp`, only to make the pictures.

## Before a pull request

```bash
golangci-lint run
```

```bash
./scripts/coverage.sh
```

The second runs all tests. It fails when a Go function was never called, and when
a button, field or function of the interface was never used. So something new in
the interface also needs a step in `e2e/click.test.mjs`.

CI runs the tests on Linux, macOS and Windows, so build paths with `filepath`.
CodeQL, Semgrep, Codecov, SonarCloud, DeepSource and CodeFactor report on the same
pushes and pull requests.
Note what changes for users under *Unreleased* in [CHANGELOG.md](CHANGELOG.md).

## Checks in CI

| Check | Where | Needs |
| --- | --- | --- |
| Tests, lint, race detector, coverage, fuzz | `.github/workflows/ci.yml` | — |
| CodeQL | GitHub default setup | — |
| Semgrep | `.github/workflows/semgrep.yml` | `SEMGREP_APP_TOKEN` secret |
| SonarCloud | `.github/workflows/ci.yml` (`sonar` job) | `SONAR_TOKEN` secret |
| Codecov | `.github/workflows/ci.yml` (`check` job) | — (OIDC tokenless for public repos) |
| DeepSource | `.github/workflows/ci.yml` (`check` job) | — (OIDC) |
| CodeFactor | GitHub App | — |

The Semgrep and SonarCloud steps skip themselves while their token is absent.
SonarCloud's Automatic Analysis must be off for the CI scan to upload. The
exclusions and analysis settings live in `sonar-project.properties`,
`.sonarcloud.properties`, `.semgrepignore`, `codecov.yml` and `.codefactor.yml`.
DeepSource keeps its settings and ignore rules in its own dashboard.

## How the parts fit together

```text
main.go ─┬─ app.go ─ menubar ── as a Mac app
         ├─ browser.go ──────── opens the page
         └─ internal/web ─┬─ internal/catalog ── internal/store ── the catalog folder
                          ├─ internal/importer ─ internal/store
                          ├─ internal/sheet ──── SVG titlesheets
                          └─ internal/lookup ─── TMDB, Discogs
```

- **Start:** `run` in `main.go` listens, opens the last catalog and shows the page.
  When DiscSelector runs already, it only shows that one. Inside a Mac app
  `runApp` does the same with a menu, and writes to a log file.
- **Stop:** *Quit* on the page, the menu bar, Ctrl+C, or on Windows and Linux
  closing the last page. Every page keeps `GET /api/alive` open, and
  `internal/web/pages.go` counts them. Requests that are still running get three
  seconds to finish.
- **Import:** `importer.Parse` turns HTML, PDF, CSV or TSV into a table of text
  and guesses what the columns mean. `importer.Run` merges it into the store. A
  preview is the same run in a transaction that is not committed.
- **Printing:** `web` collects a unit and its discs, `sheet.Render` draws the
  pages as SVG in millimetres, and the browser prints them.
- **Lookup:** `lookup` fetches, `store` keeps what was fetched. No request holds
  the catalog while it waits for TMDB or Discogs.
- **Interface:** `internal/web/static` is embedded in the program. It loads
  `/api/state` and changes things through the JSON API.

## Data

### The catalog folder

`discs.db` is a SQLite database with these tables. The full definition is
`schema` in `internal/store/store.go`.

| Table | Holds |
| --- | --- |
| `units` | Storage units: label (A to ZZ), name, type, capacity |
| `discs` | A disc in a slot of a unit; one disc for each slot |
| `loose` | Discs on *the table*; `origin` says where each was |
| `categories`, `subcategories` | The list to choose from. `same_as` shares another category's sub-categories |
| `infos` | What TMDB or Discogs said, as JSON, by a key such as `movie-603` |
| `settings` | `ui` holds the settings of the interface as JSON |

- A disc stores the **names** of its category and sub-category, so it may have
  one that is not in the list.
- `discs.info` and `loose.info` point to `infos.key`. Covers are
  `covers/<key>.jpg`, whatever the picture format is inside.
- Information older than 180 days is removed when a catalog is opened, because
  TMDB does not allow keeping it longer. The key stays.
- The journal mode is `DELETE`, not WAL, so that a copied or synchronised folder
  has everything in one file.

**Changing the tables:** raise `version` in `store.go`, add the step to
`upgrade`, and test it with a catalog of the old version. A program refuses a
catalog from a newer version.

### Your own models

`models/<id>.json`, with an optional picture `models/<id>.png` (640 × 400, at
most 2 MB):

```json
{
  "name": "Shoebox",
  "capacity": 60,
  "w": 200,
  "h": 120,
  "cols": 2,
  "pages": 1,
  "overview": false,
  "color": "#3366aa"
}
```

| Field | Meaning | Allowed |
| --- | --- | --- |
| `name` | Unique among all models | Not empty |
| `capacity` | Number of discs | 1 to 1000 |
| `w`, `h` | Size of one sheet in mm | 40 to 420 |
| `cols` | Columns on a sheet | 1 to 10, each at least 25 mm wide |
| `pages` | Sheets the discs are divided over | 1 to 20 |
| `overview` | Also a sheet with every disc | `true` or `false` |
| `color` | Frame colour | `#rrggbb` |

Rows must be at least 3 mm high. The `<id>` may have small letters, digits and
hyphens, at most 64. A unit of this model has the type `own-<id>`. A file that is
no good is listed with the reason in the program and not used.

### Outside the catalog

In `DiscSelector/` in the user's config folder: `recent.json` (catalogs used
before) and `keys.json` (keys for TMDB and Discogs). Keys never go into a
catalog, so they are not in backups. The Mac app also writes `DiscSelector.log`
there, a new one at every start.

### Built into the program

`internal/sheet/sheets.json` has the measurements of the sheets, and
`internal/store/categories.json` the original categories.

## HTTP API

It is for the interface only and may change in any version. Routes are in
`internal/web`: `web.go`, `setup.go` (models, categories, backup) and
`lookup.go`.

| Routes | For |
| --- | --- |
| `GET /api/ping`, `GET /api/state`, `POST /api/quit` | Start and stop |
| `GET /api/alive` | Held open by every page, without an answer. When it ends, the page is gone |
| `GET /api/folders`, `POST /api/catalog/{open,create,forget}` | Choosing a catalog |
| `/api/units`, `/api/units/{id}/discs/{slot}` | Units and discs |
| `POST /api/units/{id}/{move,space,table}`, `/api/table/…` | Moving discs. `move` and `space` take `preview` |
| `GET /api/library`, `PUT /api/settings`, `POST /api/import` | All discs, settings, import (`commit=1` stores) |
| `/api/models`, `/api/categories`, `/api/subcategories` | Set up |
| `/api/sources/{source}`, `/api/lookup/…`, `GET /api/infos`, `GET /covers/{key}` | Online information |
| `GET /print/unit/{id}`, `/print/model`, `/print/ruler` | Pages to print |
| `GET /export.csv`, `/phone.html`, `/backup.zip` | Files to save |

- Errors are `{"error": "…"}`. An error wrapped in `store.ErrInvalid` is shown to
  the user and gives status 400, so write its text for them.
- The interface sends `X-Catalog` with the ID of the catalog it shows. If another
  one has been opened since, the request is refused.
- A request body may be 20 MB.

### Safety

Keep these when you change the server:

- There is no login. The program listens on `127.0.0.1` and then refuses other
  host names, against DNS rebinding.
- Cross-origin requests that change something are refused.
- With `-addr` open to others, choosing folders, switching catalogs and changing
  keys are refused.
- Files in `models` and `covers` are reached through `os.Root`, which cannot
  leave the folder.
- The content security policy allows scripts from the program only.

## The interface

It uses the CSP build of Alpine.js: keep expressions in attributes simple and put
the logic in `app.js`. Bulma and Alpine are vendored; see *Code* in the README
for how to update them and the licence notices.

## Security problems

Do not open an issue for them; see [SECURITY.md](SECURITY.md).

## What does not belong in the repository

It is public. Real disc lists, Discgear's own files, sheets made by others and
the fonts stay out; see `.gitignore`. Test data is made up.

## Licence

Contributions are under `AGPL-3.0-or-later`, like the rest.
