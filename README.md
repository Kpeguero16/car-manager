<img src="assets/icon.svg" width="64" height="64" alt="">

# Garage manager

A small, self-hosted app for one mechanic who works on customers' cars. He logs each job, sees what he spent against what he charged, and prints a car's service history.

The design is settled and there is a [clickable prototype](https://khalilpeguero.me/car-manager/). The real app is being built. So far it has the setup screen, sign-in, the vehicle list (where the mechanic adds, edits, finds, archives and deletes vehicles), logging, editing and deleting a job, "All jobs", photos of parts receipts on a job, and the Settings tab. The Prices tab has the price list, where he adds, changes and removes services. Money shows charged, spent and profit for a year or for all time, by month and by vehicle. The Export tab prints a vehicle's service history and My records, and each job prints a customer receipt.

![The job form above a car's service history](docs/screenshots/cars-and-jobs.png)

## Why this exists

The shop tools he tried are built for fleets. They come with work orders, dispatching and inventory, and he would use about a quarter of them. He asked for four things:

- Track the maintenance done on each vehicle.
- Compare what he spent with what he charged.
- Keep a simple list of services and prices.
- Produce a report of the work done on a vehicle.

He also asked for a screen he can use without training. He called the interface his biggest problem with the other tools.

## What it does

### Cars & jobs

The cars sit in a list on the left, grouped by customer. Picking a car shows the form for adding a job and, under it, every job done on that car. "All jobs" at the top of the list shows every job on every car, grouped by month with totals.

A job is a date, the services done, the odometer reading, what he spent on parts, what he charged and an optional note. He logs jobs at a computer after the work is done. The date stays filled in after each save, which helps when he enters several jobs in a row. Until the end of that day, every job form starts on the date he last saved with, so a day of past jobs on several vehicles needs the date set once.

A vehicle needs a make, model and customer. Year, plate and VIN are optional. There is no separate customer page.

### Prices

![The price list](docs/screenshots/prices.png)

Each service has a name, the price he charges, what the parts usually cost, and an optional reminder in months. Picking a service on a job fills in both amounts, and several services add up. He can change either amount for that job, and the form keeps what he typed.

In the real app the list starts empty. Typing a new service on a job and pressing Enter adds it to the list. When it is the only service on that job, it takes the job's amounts. On a job with several services it starts at zero.

A service with a reminder marks a car as due once that many months have passed since it was last done. Reminders go by time, not mileage.

### Money

![Charged, spent and profit, by month and by vehicle](docs/screenshots/money.png)

Charged, spent on parts and profit, as totals, by month and by vehicle. "Spent" means parts only. The app doesn't track hours.

### Export

![A car's service history, with no money on it](docs/screenshots/export-service-history.png)

He picks a car and prints one of two documents, or saves it as a PDF:

- **Service history** is for the car's owner or a buyer. It lists the date, odometer and work done for each visit, with no money on it.
- **My records** is for him only. It adds what he spent, what he charged and the profit, and can include his parts receipts.

Each job also has a **customer receipt**. It shows his name, the date, the car, the work done and the amount he charged, printed as "Total paid".

![A customer receipt for one job](docs/screenshots/customer-receipt.png)

He can attach **parts receipts** to a job, as photos or PDFs of what he paid for parts. They show on the job in Cars & jobs, and My records is the only printout that can include them.

The service history and the customer receipt leave out the spent and profit amounts. Both print the job's note as he typed it.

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

## The prototype

The prototype is one HTML file on the `gh-pages` branch, served at the link above. Its data is made up and lives in the browser's memory, so it resets on reload and nothing is uploaded. It opens with sample cars, jobs and prices, and "First run, no data" at the bottom shows it empty. Its "today" is fixed at November 21, 2026, so the due badges don't move with the real date. It is built for a computer screen.

It exists to settle the design. The real app will be built separately, not grown from this file.

## Plan for the real app

Where it runs:

- It is hosted locally on his NAS, a Linux machine that can run Docker. The NAS has a 64-bit x86 processor (AMD64).
- He reaches it from computers on his home network, and from elsewhere through Tailscale. It serves plain HTTP and is never put on the public internet.
- It sits behind a single login, one password that he chooses on first run.
- He installs and updates it himself from a written guide.

How it is built:

- It will be written in Go. The server renders the pages, with a little hand-written JavaScript and no framework.
- It keeps its records in a SQLite database and the parts receipt files in a folder beside it.
- The database file sits on the NAS's own disk, through a Docker volume. It does not go on a network share, because file locking can be unreliable there.
- When he attaches a JPEG, PNG or HEIC photo, the app turns it into a JPEG of at most 2000 pixels on its long side and does not keep the original. When he attaches a PDF, the app keeps it and also makes a picture of each page, so My records can print its first 20 pages.

Backups:

- The app writes a safe copy of the database beside the receipts folder, using SQLite's backup feature. It does this every night and whenever he presses a backup button, and it keeps the newest 30 copies. Restoring a copy is a written procedure in the guide. A backup of the NAS should take that copy and the receipts folder, not the live database file. Copying the live file while the app is writing can produce a broken copy.
- A second button, "Download backup", downloads one zip file with the database copy and every parts receipt, so he can keep a copy away from the NAS.
- Apart from that download, its data stays on the NAS. The app never contacts the internet.

What it changes from the prototype:

- It says "vehicle" everywhere. The prototype mixes "car" and "vehicle".
- He can edit or delete a job, and edit a vehicle. The app keeps no history of changes.
- He can archive a vehicle he no longer expects to see. It leaves the list and never shows as due, its jobs still count in Money, and he can bring it back. He can delete a vehicle only while it has no jobs.
- He can remove a service from the price list. A service that no job uses is deleted. A service that old jobs use is hidden, and those jobs keep it.
- Amounts keep their cents and always show two decimals. Spent and charged include any sales tax, and the app has no tax line.
- Money shows one calendar year at a time, with a picker for earlier years and for "All time".
- A Settings tab holds the name on the printouts, the password and the backup buttons.

[GLOSSARY.md](GLOSSARY.md) defines the words the app uses. [docs/adr/](docs/adr/) records the decisions that are hard to undo.

Not decided yet:

- Which NAS software he has, such as Synology or QNAP. The install guide depends on it.

## Working on the code

You need Go, and `vipsthumbnail` from libvips to convert photos of parts receipts: `libvips-tools` on Debian and Ubuntu, `vips` in Homebrew. The browser test also needs Google Chrome or Chromium.

Run the app, with its database in `./data`:

```sh
go run ./cmd/garage -addr :8080 -data ./data
```

Settings shows the version as "dev" unless the build sets it:

```sh
go build -ldflags "-X main.version=1.0.0" ./cmd/garage
```

Remove a forgotten password and sign out every browser. The app can keep running, and the next visit shows the setup screen with the name on printouts filled in:

```sh
go run ./cmd/garage reset-password -data ./data
```

Run every test:

```sh
go test ./...
```

Tests start the whole app on an empty temporary folder and set its clock. Most send HTTP requests and read the pages that come back. One drives headless Chrome through setup, sign-out, sign-in, adding vehicles, the search box, the job form, attaching a parts receipt, the form and filter on "All jobs", and editing a job. Another checks the "show archived" switch. They skip when Chrome is missing, except in CI, where they fail. The parts receipt tests upload the sample files in `internal/app/testdata/parts-receipts`. Without `vipsthumbnail` they skip, and the browser test leaves out its check of the saved photos, except in CI, where both fail.

On every pull request, GitHub Actions runs the tests, `gofmt`, `go vet`, and a gocritic check for variables that hide an imported package. They run in the Debian 13 Go image, and each run first installs Chromium, which stands in for Chrome, and the tools for converting parts receipts.
