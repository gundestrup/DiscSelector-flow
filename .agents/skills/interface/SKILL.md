---
name: interface
description: Use when changing the page of the program - index.html, app.js, app.css, the navbar, dialogs, the classic or modern look, or the phone file.
---

# The interface

`internal/web/static` is embedded in the program. One Alpine component in
`app.js`, the CSP build of Alpine.js, and Bulma.

## Gotchas

- The CSP build allows only simple expressions in attributes and none on an
  `<iframe>`. Put logic in `app.js`.
- `index.html` may not contain `://`, `x-html`, `<iframe` or `onclick`; a Go test
  checks it. Put a web address in a constant in `app.js` and bind it.
- There are two looks, `html[data-ui=classic]` and `html[data-ui=modern]`. Check
  both, and a narrow window.
- In the modern look `.side` sticks below the navbar: its `top` and `max-height`
  must match the navbar's height.
- Every name the page uses must be in the component, and every button, field and
  function needs a step in `e2e/click.test.mjs`.
- The page holds `/api/alive` open. On Windows and Linux the program quits when
  no page does.
- `vendor/` is copied by `npm ci && sh scripts/vendor-ui.sh && sh scripts/notices.sh`.
  Do not edit it.

## Check

```bash
node --test internal/web/app_test.mjs
```

```bash
node --test e2e/click.test.mjs
```

To look at it, run `go run . -addr 127.0.0.1:8798 -no-browser <empty folder>` with
`HOME` set to a temporary folder, so that nobody's own catalog is touched. Build
first: the files are embedded.
