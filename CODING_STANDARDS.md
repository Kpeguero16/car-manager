# Coding standards

These are the rules a review checks. The full decisions are in the spec, issue #7, and in `docs/adr/`. CI already runs `gofmt` and `go vet`, so they aren't repeated here.

## Packages

Each module in the spec's "Modules" section is its own package, and code that needs a module's job calls that package.

- `records` is the only code that talks to SQLite. Its operations use the glossary's words, such as adding a vehicle, and it checks a record before saving it.
- `web` holds the handlers, the templates in `internal/web/templates`, and the CSS and JavaScript in `internal/web/static`. `app` and `cmd/garage` only pass its handler to the server.
- `signin` owns the password, sessions, first-run setup, the slowdown after wrong guesses and the name on printouts.
- `clock` is the one source of the current time. Code that needs the time takes a clock, so a test can control it.
- `app` wires the packages together, and `cmd/garage` is the program and its commands.
- `apptest` starts the whole app for tests.
- Reminders, Money, Parts receipt files and Backups each get a package when their ticket comes.

## Database upgrades

Add a table or column as a new step at the end of the `upgrades` list in `internal/records/records.go`. Leave the steps already on `main` as they are. A database that has run a step never runs it again, so an edited step would reach new databases only.

## Errors

- A mistake on a form comes back as the package's `*Problem`. Its message is what the mechanic reads on the page, in one plain sentence.
- Wrap an error once, where it enters our code from a library or the standard library, with the package name and the operation in plain words:

  ```go
  return fmt.Errorf("records: edit vehicle %d: %w", v.ID, err)
  ```

- Return errors from our own packages and named errors such as `ErrAlreadySetUp` as they are.

## Pages

- The server renders every page with `html/template`. Every change is a POST. When it saves, the server redirects to the page that shows the result.
- When a form has a mistake, the server shows the form again with the message: status 422 for a `*Problem`, 401 for a wrong password on the sign-in page, and 429 with `Retry-After` while sign-in is slowed down.
- A page that fills the tab defines the shell's `main` block, with its own `<main>` element.
- The Content-Security-Policy starts with `default-src 'self'`, so inline scripts, `<style>` blocks and `style=` attributes don't run. Put JavaScript and CSS in files in `internal/web/static`.
- Pages load nothing from outside the app, and the app sends no requests out.
- JavaScript handles only the live parts: the job form, list filtering, dragging files in, tooltips and the print button.

## Tests

- Test from the outside, at one of the two seams. Use the HTTP seam, `apptest` with tests in `internal/app`, for nearly everything. Use the browser seam, headless Chrome in `browser_test.go`, only for what needs a browser.
- A test checks what the mechanic would see or get: the text on a page, where a form leads, a file on disk. It reads no database rows and calls no function inside `records`, `signin` or `web`.
- Each rule in the spec's "Records and rules" has a test at the HTTP seam.
- In new tests, check where a request landed, with `p.Path`, before checking the page's text. A redirect to the sign-in page otherwise passes a text check on the wrong page.
- Move time with the test clock instead of sleeping.
- Test data uses made-up names.
- The browser test uses chromedp v0.24.3, whose calls differ from older examples. Copy the patterns in `browser_test.go`, and check anything new against current docs or the module's source.

## Words

Use the words in `GLOSSARY.md` in code, pages and tests. Each entry's "Avoid" list names the words to skip for that meaning, so a vehicle is never a "car".
