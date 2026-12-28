# DiscSelector-flow

A catalog and titlesheet printer for disc storage units. One Go program that runs
a local web server and shows its page in a browser window; SQLite, no login, no
cloud. The repository is public and licensed `AGPL-3.0-or-later`.

Read [README.md](README.md) for what it does and [CONTRIBUTING.md](CONTRIBUTING.md)
for how the parts fit together, the data formats and the HTTP API. This file holds
only what is easy to get wrong.

## Skills

Read the one that fits before you change anything in its area.

| Skill | When |
| --- | --- |
| [storage-units](.agents/skills/storage-units/SKILL.md) | A new box or titlesheet, or printing |
| [interface](.agents/skills/interface/SKILL.md) | The page: HTML, Alpine, Bulma, the two looks |
| [desktop-builds](.agents/skills/desktop-builds/SKILL.md) | Mac app, menu bar, icons, opening and quitting |
| [release](.agents/skills/release/SKILL.md) | Version, changelog, pictures, publishing |

## Check

```bash
go test ./...
```

```bash
golangci-lint run
```

```bash
./scripts/coverage.sh
```

The last one runs all tests, the clicks in a real Chrome too. It fails when a Go
function was never called or a part of the interface was never used.

## Rules

- Do not commit or push unless asked.
- Never add real disc lists, files made by Discgear, MediaRange or other people,
  their artwork or logos, or the fonts. See `.gitignore`. Test data is made up.
- No CDN and no requests to the internet except TMDB and Discogs, with the user's
  own keys. Tests never use the internet.
- Keep the safety of the server: see *Safety* in CONTRIBUTING.md.
- A new dependency needs a reason. After changing `go.mod` or `package.json`, run
  `sh scripts/notices.sh`.
- CI runs on Linux, macOS and Windows: build paths with `filepath`.
- Say what changes for users in [CHANGELOG.md](CHANGELOG.md).
