# Coding standards

Rules for code in this repo. Follow them when you write code, and check a diff against them when you review one. The decisions behind them are in the spec, issue #7, and in `docs/adr/`.

## Packages

Each module in the spec's "Modules" section is its own package, and code that needs a module's job calls that package.

- `records` is the only code that talks to SQLite. Its operations use the glossary's words, such as adding a vehicle, and it checks a record before saving it.
- `records` also keeps each parts receipt's row and its files in step, using `partsreceipts` for the files. Other code attaches, removes and opens parts receipts through `records`.
- `reminders` applies the reminder rule and `money` adds up the totals. Each computes from rows `records` reads in one query (`LastHad` and `MonthTotals`) and never opens the database. `reminders` takes today's date from its caller, which gets it from `clock`.
- `web` holds the handlers, templates and static files. `app` and `cmd/garage` pass its handler to the server and handle no requests themselves.
- `signin` owns the password, sessions, first-run setup, the slowdown after wrong guesses and the name on printouts.
- `clock` is the one source of the current time. Code that needs the time takes a clock, so a test can control it.

## Database upgrades

Add a table or column as a new step at the end of the `upgrades` list in `internal/records/records.go`, and leave a step that has shipped as it is. A database never runs a step twice, so an edited step would reach new databases only.

## Errors

- A mistake on a form comes back as the package's `*Problem`. Its message is what the mechanic reads on the page, in one plain sentence.
- In `records` and `signin`, wrap a library's error once, with the package and the operation, before it leaves the package:

  ```go
  return fmt.Errorf("records: edit vehicle %d: %w", v.ID, err)
  ```

  A helper can return the library's error for its caller to wrap. Errors the package defines, such as `*Problem`, `*WaitError` and `ErrNoVehicle`, and errors from our other packages pass through as they are.

## Pages

- Every change is a POST. When it saves, the server redirects to the page that shows the result.
- When a form has a mistake, the server shows the form again with the message: status 422 for a `*Problem`, 401 for a wrong password on the sign-in page, and 429 with `Retry-After` during the wait after wrong guesses.
- A handler passes its template one page struct, such as `formPage` or `vehicleFormPage`. Each screen has its own.
- A page that fills the tab defines the shell's `main` block, with its own `<main>` element.
- The Content-Security-Policy starts with `default-src 'self'`, so inline scripts, `<style>` blocks and `style=` attributes don't run. Put JavaScript and CSS in static files.
- Pages load only files the app serves, and the app never contacts the internet.
- Hand-written JavaScript handles only the live parts the spec's "Shape" section names, plus the print button.

## Tests

- Test from the outside, at one of the two seams. Use the HTTP seam, `apptest` with tests in `internal/app`, for nearly everything. Use the browser seam, headless Chrome in `browser_test.go`, only for what needs a browser.
- A test checks what the mechanic would see or get: the text on a page, where a form leads, a file on disk. It reads no database rows and calls no function inside `records`, `signin` or `web`.
- Each rule in the spec's "Records and rules" has a test at the HTTP seam.
- Move time with the test clock instead of sleeping.
- The chromedp version in `go.mod` has calls that differ from older examples. Copy the patterns in `browser_test.go`, and check anything new against current docs or the module's source.

## Words

Use the words in `GLOSSARY.md` in code, pages and tests, and skip the words each entry lists under "Avoid" for that meaning.
