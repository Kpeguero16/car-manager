<img src="assets/icon.svg" width="64" height="64" alt="">

# Garage manager

A small, self-hosted app for one mechanic who works on customers' vehicles. He logs each job, sees what he spent against what he charged, and prints a vehicle's service history.

Version 1.0.0 is out. It runs in Docker on a NAS and opens in a browser on his home network.

- [Install guide](docs/install.md), for OpenMediaVault: install, reach it over Tailscale, update, restore, reset the password, back it up.
- [Release v1.0.0](https://github.com/Kpeguero16/garage-manager/releases/tag/v1.0.0)
- Image: `ghcr.io/kpeguero16/garage-manager`, tagged with each version and `latest`.

![A vehicle's page, with two services typed on the job form and the vehicle's jobs under it](docs/screenshots/vehicles-and-jobs.png)

The screenshots use made-up customers and data.

## Why this exists

The shop tools he tried are built for fleets. They come with work orders, dispatching and inventory, and he would use about a quarter of them. He asked for four things:

- Track the maintenance done on each vehicle.
- Compare what he spent with what he charged.
- Keep a simple list of services and prices.
- Produce a report of the work done on a vehicle.

He also asked for a screen he can use without training. He called the interface his biggest problem with the other tools.

## What it does

The app has five tabs: Vehicles & jobs, Money, Prices, Export and Settings. [GLOSSARY.md](GLOSSARY.md) defines the words it uses.

### Vehicles & jobs

His vehicles sit in a list on the left, grouped by customer, with a search box above them. Picking a vehicle shows its customer, plate, latest odometer and totals, a form for adding a job and, under it, every job on that vehicle, newest first.

A job is a date, the services done, the odometer reading, what he spent on parts, what he charged and an optional note. He types part of a service's name and presses Enter, and the amounts fill in from his price list. Several services add up, and an amount he types himself stays as he typed it. He logs jobs at a computer after the work is done. Until the end of that day, every job form starts on the date he last saved with, so a day of past jobs on several vehicles needs the date set once.

A vehicle needs a make, model and customer. Year, plate and VIN are optional. There is no separate customer page. He can edit or delete a job and edit a vehicle. He can archive a vehicle he no longer expects to see: it leaves the list and never shows as due, its jobs still count in Money, and he can bring it back. He can delete a vehicle only while it has no jobs.

"All jobs" at the top of the list shows every job on every vehicle, grouped by month with totals, with a filter and a job form that asks for the vehicle.

![All jobs, grouped by month, with the job form and filter above them](docs/screenshots/all-jobs.png)

### Parts receipts

He can attach photos or PDFs of what he paid for parts, either while logging a job or later. He picks them with a button or drags them onto the page. Each job row shows how many parts receipts it has, and opening them shows each one, full size on a click, with a way to remove it.

The app takes JPEG, PNG, HEIC and PDF files up to 25 MB each, and checks the type by the file's content, not its name. A photo is stored as a JPEG of at most 2000 pixels on its long side, turned upright. A PDF is kept as uploaded, with a picture of each of its first 20 pages for printing.

![A job's parts receipts, two photos of a parts store receipt](docs/screenshots/parts-receipts.png)

### Prices

Each service has a name, the price he charges, what the parts usually cost, and an optional reminder in months. The list starts empty. Typing a new service on a job adds it to the list. When it is the only service on that job it takes the job's amounts, and on a job with several services it starts at zero. Changing a service's amounts leaves saved jobs alone, and renaming it renames it everywhere. A service he removes stays on the old jobs that have it.

![The price list, with what he charges, what parts usually cost, a reminder and the profit on each service](docs/screenshots/prices.png)

### Reminders

A service with a reminder marks a vehicle as due once that many months have passed since the vehicle last had it. Due vehicles are marked in the list, the first tab shows how many there are, and a due vehicle's heading names the service and how long ago he did it. Logging the service again clears it. Reminders go by time, not mileage.

### Money

Money shows charged, spent on parts and profit for one calendar year, with a bar for each month and a table by vehicle. A picker switches to other years and to "All time". "Spent" means parts only, and the app doesn't track hours. Amounts keep their cents, and spent and charged include any sales tax.

![Money for 2026: the three totals, a chart by month and a table by vehicle](docs/screenshots/money.png)

### Printouts

He picks a vehicle on the Export tab, or presses Export on its page, and prints one of two documents or saves it as a PDF:

- **Service history** is for the vehicle's customer or a buyer. It lists the date, odometer and work done for each job, with no money on it.
- **My records** is for him only. It adds what he spent, what he charged and the profit, and by default ends with his parts receipts.

![A vehicle's service history on the Export tab, with no money on it](docs/screenshots/export-service-history.png)

Each job also has a **customer receipt**. It shows the name on printouts, the job's number and date, the vehicle, the work done and the amount he charged as "Total paid".

![A customer receipt for one job](docs/screenshots/customer-receipt.png)

The service history and the customer receipt never show what he spent or his profit. Every printout prints in black on white, whatever the screen's colors.

### Settings and backups

Settings holds the name on printouts, the password and the backups, and shows the app's version. Changing the password signs out every other browser.

The app writes a safe copy of its database every night at 3:00 and whenever he presses "Back up now", and keeps the newest 30. "Download backup" gives him one zip with a fresh safe copy and every parts receipt, to keep off the NAS. The install guide has the steps to [restore a safe copy](docs/install.md#restore-a-safe-copy) and says [what to include in a NAS backup](docs/install.md#include-the-app-in-your-nas-backup).

## What it leaves out

These are left out on purpose, so there is less to learn:

- Work orders and job statuses
- Scheduling and dispatch
- Parts inventory
- Invoices and payment tracking. The customer receipt is a printout, not a bill.
- Customer accounts and contact records
- More than one user
- Hours and labor tracking
- A phone layout

## Install

The [install guide](docs/install.md) walks through OpenMediaVault's screens. In short, the app needs:

- A 64-bit x86 (AMD64) Linux machine with Docker and Docker Compose.
- A data folder on that machine's own disk, not a network share, because SQLite's file locking can be unreliable there.
- [compose.yaml](compose.yaml), with `GARAGE_DATA_DIR` set to that folder and `TZ` set to his time zone.

It serves plain HTTP on port 8080 and is never put on the public internet. He reaches it from computers on his home network, and from elsewhere [through Tailscale](docs/install.md#reach-the-app-over-tailscale). The first visit shows a setup page that asks for a password and the name to use on printouts.

To [update](docs/install.md#update), pull the new image and start the app again. If the new version changes how records are stored, the app makes a safe copy before it upgrades them. A forgotten password is [reset from the NAS](docs/install.md#reset-the-password).

## How it's built

- One Go program runs in one Docker container. The server renders every page, with a little hand-written JavaScript and no framework. [docs/adr/](docs/adr/) records the decisions behind that.
- Records live in a SQLite database, opened with a pure-Go driver. Parts receipt files sit in a folder beside it, and safe copies in another.
- `vipsthumbnail` converts photos, and `pdftoppm` and `pdfinfo` read PDFs. The image installs them from Debian 13.
- One password guards the app, stored as a slow salted hash. A browser stays signed in for 30 days, and the app slows down wrong guesses.
- Apart from "Download backup", its data stays on the NAS. The app never contacts the internet.
- The pages follow the computer's light or dark setting.

[Issue #7](https://github.com/Kpeguero16/garage-manager/issues/7) is the full spec for version 1.

## Working on the code

To run the app or its tests outside Docker, install Go, libvips, Poppler and Google Chrome or Chromium. On Debian and Ubuntu the conversion packages are `libvips-tools` and `poppler-utils`. Homebrew calls them `vips` and `poppler`.

Run the app, with its data in `./data`, and open http://localhost:8080:

```sh
go run ./cmd/garage -addr :8080 -data ./data
```

Settings shows the version as "dev" unless the build sets it:

```sh
go build -ldflags "-X main.version=1.0.0" ./cmd/garage
```

Remove a forgotten password and sign out every browser. The app can keep running, and the next visit shows the setup page with the name on printouts filled in:

```sh
go run ./cmd/garage reset-password -data ./data
```

Run every test:

```sh
go test ./...
```

Tests start the whole app on an empty temporary folder and set its clock. Most send HTTP requests and read the pages that come back. The rest drive headless Chrome through what only a browser can show: the job form, the filters, dragging in parts receipts, and that each printout prints. Those skip when Chrome is missing, except in CI, where they fail. The parts receipt tests upload the sample files in `internal/app/testdata/parts-receipts`, and skip without `vipsthumbnail`, again except in CI.

[CODING_STANDARDS.md](CODING_STANDARDS.md) has the rules for code in this repo. On every pull request, GitHub Actions runs the tests, formatting, `go vet` and the gocritic import-shadowing check in the Dockerfile's `test` stage, which uses the same Debian 13 base as the released image.

## Releasing

Pushing a tag in the form `v1.2.3` publishes a Linux AMD64 image to `ghcr.io/kpeguero16/garage-manager` under that tag and `latest`. The tagged version appears in Settings. The package is public, so the NAS pulls it without a GitHub login.

## The prototype

A [clickable prototype](https://khalilpeguero.me/garage-manager/) settled the design before the app was built. It is one HTML file on the `gh-pages` branch, with made-up data that lives in the browser and resets on reload. The app follows its layout, says "vehicle" where the prototype mixes "car" and "vehicle", and adds editing, archiving, parts receipts, Settings and backups.
