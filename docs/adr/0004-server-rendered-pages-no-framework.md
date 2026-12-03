# Server-rendered pages with no JavaScript framework

The Go server renders every page as HTML. A small amount of hand-written JavaScript handles the live parts, such as filling in the amounts when services are picked and filtering lists. There is no JavaScript framework and no build step, so the app is one Go program with nothing else to build or update. The prototype is a single-page app, and the real app does not copy that on purpose.

## Considered options

- htmx for swapping parts of a page. It would mean less hand-written JavaScript and one more library to learn and keep.
- A single-page app with a JSON API. It is the closest to the prototype, and it needs an API layer and a much larger body of JavaScript.
