# Coding standards

Rules for code in this repo. Follow them when you write code, and check a diff against them when you review one. The decisions behind them are in the spec, issue #7, and in `docs/adr/`.

## Packages

Each module in the spec's "Modules" section is its own package, and code that needs a module's job calls that package.

- `records` is the only code that talks to SQLite. Its operations use the glossary's words, such as adding a vehicle, and it checks a record before saving it.
- `web` holds the handlers, the templates in `internal/web/templates`, and the CSS and JavaScript in `internal/web/static`. `app` and `cmd/garage` only pass its handler to the server.
- `signin` owns the password, sessions, first-run setup, the slowdown after wrong guesses and the name on printouts.
- `clock` is the one source of the current time. Code that needs the time takes a clock, so a test can control it.

## Database upgrades

Add a table or column as a new step at the end of the `upgrades` list in `internal/records/records.go`, and keep the steps already on `main` as they are. A database that has run a step never runs it again, so an edited step would reach new databases only.

## Errors

- A mistake on a form comes back as the package's `*Problem`. Its message is what the mechanic reads on the page, in one plain sentence.
- In `records` and `signin`, every error an exported function returns says which package and operation failed. Wrap a library's error once, where it happens:

  ```go
  return fmt.Errorf("records: edit vehicle %d: %w", v.ID, err)
  ```

  A private helper can return the library's error for its exported caller to wrap. An error from another of our packages already says where it came from.

## Pages

- Every change is a POST. When it saves, the server redirects to the page that shows the result.
- When a form has a mistake, the server shows the form again with the message: status 422 for a `*Problem`, 401 for a wrong password on the sign-in page, and 429 with `Retry-After` during the wait after wrong guesses.
- A handler passes its template one page struct, such as `formPage` or `vehiclesPage`.
- A page that fills the tab defines the shell's `main` block, with its own `<main>` element.
- The Content-Security-Policy starts with `default-src 'self'`, so inline scripts, `<style>` blocks and `style=` attributes don't run. Put JavaScript and CSS in static files.
- Pages load only files the app serves, and the app talks only to the browsers that open it.
- Hand-written JavaScript handles only the live parts the spec's "Shape" section names, plus the print button.

## Tests

- Test from the outside, at one of the two seams. Use the HTTP seam, `apptest` with tests in `internal/app`, for nearly everything. Use the browser seam, headless Chrome in `browser_test.go`, only for what needs a browser.
- A test checks what the mechanic would see or get: the text on a page, where a form leads, a file on disk. It reads no database rows and calls no function inside `records`, `signin` or `web`.
- Each rule in the spec's "Records and rules" has a test at the HTTP seam.
- Move time with the test clock instead of sleeping.
- The chromedp version in `go.mod` has calls that differ from older examples. Copy the patterns in `browser_test.go`, and check anything new against current docs or the module's source.

## Words

Use the words in `GLOSSARY.md` in code, pages and tests. Each entry's "Avoid" list names the words to skip for that meaning, so a vehicle is never a "car".
