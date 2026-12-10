package app_test

import (
	"archive/zip"
	"encoding/binary"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"garage/internal/app"
	"garage/internal/apptest"
	"garage/internal/clock"
)

func TestBackUpNowMakesACopyOfLiveRecords(t *testing.T) {
	a, b := setUp(t)
	vehicle := addVehicle(t, b, accord)
	b.Get("/settings").Shows(t, "Back up now", "Download backup")

	p := b.Post("/settings/backup", nil)
	if p.Path != "/settings" || p.Status != 200 {
		t.Fatalf("Back up now ended on %s with status %d", p.Path, p.Status)
	}
	p.Shows(t, "Last safe copy", "Nov 21, 2026 at 9:00 AM UTC")

	copies := safeCopies(t, a.DataDir)
	showCopiedVehicle(t, copies[len(copies)-1], vehicle.Path)
}

func safeCopies(t *testing.T, dir string) []string {
	t.Helper()
	copies, err := filepath.Glob(filepath.Join(dir, "backups", "*.db"))
	if err != nil || len(copies) == 0 {
		t.Fatalf("find safe copies: %v, %v", copies, err)
	}
	return copies
}

func showCopiedVehicle(t *testing.T, copyPath, vehiclePath string) {
	t.Helper()
	data, err := os.ReadFile(copyPath)
	if err != nil {
		t.Fatal(err)
	}
	showRestoredVehicle(t, data, vehiclePath)
}

func showRestoredVehicle(t *testing.T, data []byte, vehiclePath string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, app.DatabaseFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
	b := apptest.StartIn(t, dir, clock.NewManual(apptest.Start)).Browser()
	b.SignIn(password)
	b.Get(vehiclePath).Shows(t, "Honda Accord")
}

func TestBackupsKeepTheNewestThirty(t *testing.T) {
	a, b := setUp(t)
	oldest := safeCopies(t, a.DataDir)[0]
	for range 30 {
		p := b.Post("/settings/backup", nil)
		if p.Status != 200 || p.Path != "/settings" {
			t.Fatalf("Back up now ended on %s with status %d", p.Path, p.Status)
		}
	}
	if got := len(safeCopies(t, a.DataDir)); got != 30 {
		t.Errorf("kept %d safe copies, want 30", got)
	}
	if _, err := os.Stat(oldest); !os.IsNotExist(err) {
		t.Errorf("the oldest safe copy should be gone: %v", err)
	}
}

func TestNightlyBackupUsesTheAppsTimeZone(t *testing.T) {
	zone := time.FixedZone("EST", -5*60*60)
	c := clock.NewManual(time.Date(2026, 11, 21, 2, 58, 0, 0, zone))
	a := apptest.StartIn(t, t.TempDir(), c)
	b := a.Browser()
	b.SetUp(password, "Main Street Garage")
	vehicle := addVehicle(t, b, accord)
	c.Advance(time.Minute)
	b.Get("/settings").Lacks(t, "Nov 21, 2026 at 3:00 AM EST")
	c.Advance(time.Minute)
	b.Get("/settings").Shows(t, "Nov 21, 2026 at 3:00 AM EST")
	copies := safeCopies(t, a.DataDir)
	showCopiedVehicle(t, copies[len(copies)-1], vehicle.Path)
}

func TestStartupCatchesUpWhenTheLastBackupIsMoreThanADayOld(t *testing.T) {
	a, b := setUp(t)
	b.Post("/settings/backup", nil)
	vehicle := addVehicle(t, b, accord)
	a.Stop()
	a.Clock.Advance(24 * time.Hour)
	a = apptest.StartIn(t, a.DataDir, a.Clock)
	b = a.Browser()
	b.SignIn(password)
	b.Get("/settings").Shows(t, "Nov 21, 2026 at 9:00 AM UTC")
	a.Stop()
	a.Clock.Advance(time.Minute)
	a = apptest.StartIn(t, a.DataDir, a.Clock)
	b = a.Browser()
	b.SignIn(password)
	b.Get("/settings").Shows(t, "Nov 22, 2026 at 9:01 AM UTC")
	copies := safeCopies(t, a.DataDir)
	showCopiedVehicle(t, copies[len(copies)-1], vehicle.Path)
}

func TestDownloadBackupIncludesFreshRecordsAndTheWholePartsReceiptsFolder(t *testing.T) {
	a, b := setUp(t)
	vehicle := addVehicle(t, b, accord)
	dir := filepath.Join(a.DataDir, app.PartsReceiptsFolder)
	if err := os.MkdirAll(filepath.Join(dir, "scan", "pages"), 0o750); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		app.PartsReceiptsFolder + "/photo.jpg":         "photo bytes",
		app.PartsReceiptsFolder + "/scan/original.pdf": "original bytes",
		app.PartsReceiptsFolder + "/scan/pages/1.jpg":  "page bytes",
	}
	for name, data := range want {
		if err := os.WriteFile(filepath.Join(a.DataDir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	p := b.Post("/settings/backup/download", nil)
	if p.Status != 200 || p.Header.Get("Content-Type") != "application/zip" ||
		!strings.HasPrefix(p.Header.Get("Content-Disposition"), "attachment;") {
		t.Fatalf("Download backup returned %d with headers %v", p.Status, p.Header)
	}
	z, err := zip.NewReader(strings.NewReader(p.Body), int64(len(p.Body)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := z.Open(app.PartsReceiptsFolder); err != nil {
		t.Fatalf("open the parts receipts folder in the zip: %v", err)
	}
	for name, data := range want {
		f, err := z.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(f)
		f.Close()
		if err != nil || string(got) != data {
			t.Errorf("read %s from the zip: %q, %v", name, got, err)
		}
	}
	f, err := z.Open(app.DatabaseFile)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := io.ReadAll(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	showRestoredVehicle(t, snapshot, vehicle.Path)
}

// A download made while another browser removes parts receipts or deletes
// jobs holds every file its records name. A parts receipt's file is stored
// before its row is saved, so attaching one can't put a row without its file
// in a download. Removing one or deleting its job can: a download that
// copied the database just before a row went could reach the folder after
// the file went. So in each round the other browser makes one kind of change
// over and over while this browser downloads. Whether a download lands
// between a row and its file depends on timing, so a broken app can pass
// this test, but a working one never fails it.
func TestADownloadTakenWhilePartsReceiptsAreRemovedOrJobsDeletedHasEveryFileItsRecordsName(t *testing.T) {
	needsVips(t)
	b, accordPage := vehicleWithJobs(t)
	oil := job{date: "2026-11-18", services: []string{"Oil change"}}
	photo := func(name string) apptest.File { return sample(t, "wide.jpg", name) }
	// saveJob saves a job with parts receipts sent with the job form and
	// returns its number.
	saveJob := func(files ...apptest.File) string {
		t.Helper()
		p := b.PostFiles(accordPage+"/jobs", oil.form(), "parts_receipt", files...)
		saved := savedJob.FindStringSubmatch(p.Body)
		if p.Status != http.StatusOK || p.Path != accordPage || saved == nil {
			t.Fatalf("saving a job with parts receipts ended on %s with status %d", p.Path, p.Status)
		}
		return saved[1]
	}

	// This parts receipt stays, so every download has one to open.
	saveJob(photo("kept.jpg"))
	other := b.Copy()
	// A change is a form the other browser sends, and the page it ends on.
	type change struct{ path, endsOn string }
	for round := range 8 {
		var changes []change
		if round%2 == 0 {
			// Remove each parts receipt of a job, some sent with the job
			// form and one added from its panel.
			sent := make([]apptest.File, 6)
			for i := range sent {
				sent[i] = photo(fmt.Sprintf("round %d scan %d.jpg", round, i+1))
			}
			panel := accordPage + "/jobs/" + saveJob(sent...) + "/parts-receipts"
			p := b.PostFiles(panel, nil, "parts_receipt", photo(fmt.Sprintf("round %d panel.jpg", round)))
			pictures := slices.Sorted(maps.Values(photos(t, p)))
			if p.Status != http.StatusOK || p.Path != panel || len(pictures) != len(sent)+1 {
				t.Fatalf("round %d: adding a parts receipt ended on %s with status %d and %d parts receipts, want %d", round, p.Path, p.Status, len(pictures), len(sent)+1)
			}
			for _, picture := range pictures {
				changes = append(changes, change{panel + "/" + strings.TrimPrefix(picture, "/parts-receipts/") + "/remove", panel})
			}
		} else {
			// Delete jobs that each have a parts receipt. A removal waits
			// for a download, and a deletion after it would wait too, so
			// the two don't mix in one round.
			for i := range 6 {
				number := saveJob(photo(fmt.Sprintf("round %d job %d.jpg", round, i+1)))
				changes = append(changes, change{accordPage + "/jobs/" + number + "/delete", accordPage})
			}
		}

		started, done := make(chan struct{}), make(chan struct{})
		var problem string
		go func() {
			defer close(done)
			for i, c := range changes {
				got, err := other.TryPost(c.path, nil)
				if err != nil || got.Status != http.StatusOK || got.Path != c.endsOn {
					problem = fmt.Sprintf("%s ended on %q with status %d (%v)", c.path, got.Path, got.Status, err)
					return
				}
				if i == 0 {
					close(started)
				}
			}
		}()
		// Download once the first change is made, while the rest go on.
		select {
		case <-started:
		case <-done:
		}
		p := b.Post("/settings/backup/download", nil)
		<-done
		if problem != "" {
			t.Fatalf("round %d: %s", round, problem)
		}
		if p.Status != http.StatusOK {
			t.Fatalf("round %d: the download returned %d", round, p.Status)
		}

		restored := restoreDownload(t, p.Body)
		opened := 0
		for _, m := range partsReceiptsLink.FindAllStringSubmatch(restored.Get("/vehicles").Body, -1) {
			for name, picture := range photos(t, restored.Get(m[1])) {
				if got := restored.Follow(picture); got.Status != http.StatusOK {
					t.Errorf("round %d: the download lists %s on %s, and its picture returns %d", round, name, m[1], got.Status)
				}
				opened++
			}
		}
		if opened == 0 {
			t.Errorf("round %d: the restored app shows no parts receipt to open", round)
		}
	}
}

var (
	// partsReceiptsLink is the link in a job row's "Parts receipts" cell.
	partsReceiptsLink = regexp.MustCompile(`<a class="rc[^"]*" href="([^"]+)"`)
	// savedJob is the message after a save, with the job's number.
	savedJob = regexp.MustCompile(`Saved job (\d+)`)
)

// restoreDownload puts the database and the parts receipts folder from a
// download's zip in a new data folder, and returns a signed-in browser on an
// app started there.
func restoreDownload(t *testing.T, body string) *apptest.Browser {
	t.Helper()
	z, err := zip.NewReader(strings.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, f := range z.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		dst := filepath.Join(dir, filepath.FromSlash(f.Name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			t.Fatal(err)
		}
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	restored := apptest.StartIn(t, dir, clock.NewManual(apptest.Start)).Browser()
	restored.SignIn(password)
	return restored
}

// The version 6 fixture was created by 2215b07 by setting up the app and
// adding the Accord through HTTP. The version 6 conflict fixture has one
// extra table named parts_receipts, so the next upgrade cannot create that
// table. The version 5 conflict fixture is the version 6 one with the
// reminder column dropped and user_version set to 5 in the sqlite3 shell, so
// its upgrade adds that column and then fails on the next step.
func installOldDatabase(t *testing.T, fixture string) string {
	t.Helper()
	dir := t.TempDir()
	putDatabase(t, dir, fixture)
	return dir
}

// putDatabase replaces the database in dir with a fixture, as the restore
// steps in the guide do.
func putDatabase(t *testing.T, dir, fixture string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "backups", fixture))
	if err != nil {
		t.Fatal(err)
	}
	for _, companion := range []string{"-wal", "-shm"} {
		if err := os.RemoveAll(filepath.Join(dir, app.DatabaseFile+companion)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, app.DatabaseFile), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// failedStart starts the app on dir, expects the upgrade to fail, and
// returns the error it stopped with.
func failedStart(t *testing.T, dir string, c *clock.Manual) error {
	t.Helper()
	a, err := app.New(app.Config{DataDir: dir, Clock: c})
	if a != nil {
		a.Close()
		t.Fatal("startup returned an app after a failed upgrade")
	}
	if err == nil {
		t.Fatal("startup did not report the failed upgrade")
	}
	return err
}

func copySchemaVersion(t *testing.T, path string) uint32 {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// The SQLite file header stores user_version as a big-endian integer
	// at offset 60. Read it before opening the copy can upgrade it.
	var version [4]byte
	if _, err := f.ReadAt(version[:], 60); err != nil {
		t.Fatal(err)
	}
	return binary.BigEndian.Uint32(version[:])
}

func TestStartupBacksUpAnEarlierDatabaseBeforeUpgrading(t *testing.T) {
	dir := installOldDatabase(t, "version-6.db")
	a := apptest.StartIn(t, dir, clock.NewManual(apptest.Start))
	b := a.Browser()
	b.SignIn(password)
	b.Get("/vehicles/1").Shows(t, "Honda Accord")
	a.Stop()
	if got := copySchemaVersion(t, filepath.Join(dir, app.DatabaseFile)); got <= 6 {
		t.Errorf("the database stayed on version %d", got)
	}
	copies := safeCopies(t, dir)
	if len(copies) != 1 {
		t.Fatalf("startup made %d safe copies, want one", len(copies))
	}
	if got := copySchemaVersion(t, copies[0]); got != 6 {
		t.Errorf("the safe copy is version %d, want the original version 6", got)
	}
	showCopiedVehicle(t, copies[0], "/vehicles/1")
}

func TestFailedUpgradeStopsStartupAndNamesTheSafeCopy(t *testing.T) {
	dir := installOldDatabase(t, "version-6-conflict.db")
	err := failedStart(t, dir, clock.NewManual(apptest.Start))
	copies := safeCopies(t, dir)
	if len(copies) != 1 || !strings.Contains(err.Error(), copies[0]) {
		t.Fatalf("startup error %q did not name the safe copy %v", err, copies)
	}
	if got := copySchemaVersion(t, copies[0]); got != 6 {
		t.Errorf("the safe copy is version %d, want the original version 6", got)
	}
}

// After a failed upgrade, Docker restarts the app and each start tries the
// upgrade again. A new safe copy on each try would push the older copies out.
// The version 5 fixture's upgrade fails after one step succeeds, so a
// half-done upgrade would also show here as a changed database.
func TestRestartsAfterAFailedUpgradeMakeNoNewSafeCopies(t *testing.T) {
	dir := installOldDatabase(t, "version-5-conflict.db")
	c := clock.NewManual(apptest.Start)
	failedStart(t, dir, c)
	copies := safeCopies(t, dir)
	for range 2 {
		c.Advance(time.Minute)
		if err := failedStart(t, dir, c); !strings.Contains(err.Error(), copies[0]) {
			t.Errorf("a restart's error %q did not name the safe copy %s", err, copies[0])
		}
	}
	if got := safeCopies(t, dir); !slices.Equal(got, copies) {
		t.Errorf("restarts after a failed upgrade left safe copies %v, want %v", got, copies)
	}
	if got := copySchemaVersion(t, copies[0]); got != 5 {
		t.Errorf("the safe copy is version %d, want the original version 5", got)
	}
	if got := copySchemaVersion(t, filepath.Join(dir, app.DatabaseFile)); got != 5 {
		t.Errorf("the failed upgrade left the database on version %d, want 5", got)
	}
}

// A database that differs from the newest safe copy gets a copy of its own
// before the upgrade.
func TestStartupCopiesADatabaseThatDiffersFromTheNewestCopy(t *testing.T) {
	dir := installOldDatabase(t, "version-6-conflict.db")
	c := clock.NewManual(apptest.Start)
	failedStart(t, dir, c)
	putDatabase(t, dir, "version-6.db")
	c.Advance(time.Minute)
	apptest.StartIn(t, dir, c)
	copies := safeCopies(t, dir)
	if len(copies) != 2 {
		t.Fatalf("startup left %d safe copies, want the older one and a new one", len(copies))
	}
	if got := copySchemaVersion(t, copies[1]); got != 6 {
		t.Errorf("the new safe copy is version %d, want the original version 6", got)
	}
	showCopiedVehicle(t, copies[1], "/vehicles/1")
}

func TestStartupAtThreeMakesTheNightlyCopy(t *testing.T) {
	zone := time.FixedZone("EST", -5*60*60)
	c := clock.NewManual(time.Date(2026, 11, 21, 2, 59, 0, 0, zone))
	a := apptest.StartIn(t, t.TempDir(), c)
	b := a.Browser()
	b.SetUp(password, "Main Street Garage")
	a.Stop()

	c.Advance(time.Minute)
	a = apptest.StartIn(t, a.DataDir, c)
	b = a.Browser()
	b.SignIn(password)
	b.Get("/settings").Shows(t, "Nov 21, 2026 at 3:00 AM EST")
}

func TestDownloadAfterClockMovesBackKeepsTheFreshCopy(t *testing.T) {
	a, b := setUp(t)
	for range 29 {
		b.Post("/settings/backup", nil)
	}
	a.Clock.Advance(-time.Hour)
	p := b.Post("/settings/backup/download", nil)
	if p.Status != 200 || p.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("Download backup after setting the clock back returned %d with headers %v", p.Status, p.Header)
	}
	b.Get("/settings").Shows(t, "Nov 21, 2026 at 8:00 AM UTC")
	if got := len(safeCopies(t, a.DataDir)); got != 30 {
		t.Errorf("kept %d safe copies, want 30", got)
	}
}
