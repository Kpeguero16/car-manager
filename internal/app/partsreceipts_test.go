package app_test

import (
	"bytes"
	"html"
	"image"
	_ "image/jpeg" // reads the stored photos
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"garage/internal/app"
	"garage/internal/apptest"
	"garage/internal/clock"
)

// haveVips reports whether vipsthumbnail is here to convert photos. In CI it
// must be, and the test fails without it.
func haveVips(t *testing.T) bool {
	t.Helper()
	if _, err := exec.LookPath("vipsthumbnail"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("CI has no vipsthumbnail to convert photos")
		}
		return false
	}
	return true
}

// needsVips skips a test that converts photos when vipsthumbnail is
// missing, except in CI, where it fails.
func needsVips(t *testing.T) {
	t.Helper()
	if !haveVips(t) {
		t.Skip("no vipsthumbnail to convert photos; install libvips-tools")
	}
}

// sample reads a sample file kept in testdata/parts-receipts, under the name
// the mechanic's computer would give it.
func sample(t *testing.T, file, name string) apptest.File {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "parts-receipts", file))
	if err != nil {
		t.Fatal(err)
	}
	return apptest.File{Name: name, Content: b}
}

// stored returns the names of the files in the parts receipts folder.
func stored(t *testing.T, a *apptest.App) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(a.DataDir, app.PartsReceiptsFolder))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// partsReceiptCells reads the "Parts receipts" cell of each job row, top row
// first.
func partsReceiptCells(p apptest.Page) []string {
	var cells []string
	for _, m := range partsReceiptCell.FindAllStringSubmatch(p.Body, -1) {
		cells = append(cells, text(m[1]))
	}
	return cells
}

var partsReceiptCell = regexp.MustCompile(`(?s)<td class="rcs[^"]*">(.*?)</td>`)

// shownPhoto is a parts receipt as a job's parts receipts show it: its name
// and the address of its picture.
var shownPhoto = regexp.MustCompile(`<img src="(/parts-receipts/\d+)" alt="Open ([^"]*)">`)

// photos reads the parts receipts a job's parts receipts show, by name, with
// the address of each picture.
func photos(t *testing.T, p apptest.Page) map[string]string {
	t.Helper()
	found := map[string]string{}
	for _, m := range shownPhoto.FindAllStringSubmatch(p.Body, -1) {
		found[html.UnescapeString(m[2])] = m[1]
	}
	return found
}

// fetchPhoto opens a picture's address and returns its width and height. It
// fails the test unless it is a JPEG.
func fetchPhoto(t *testing.T, b *apptest.Browser, path string) (int, int) {
	t.Helper()
	p := b.Get(path)
	if p.Status != http.StatusOK || p.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("%s returned %d with type %q, want a JPEG", path, p.Status, p.Header.Get("Content-Type"))
	}
	cfg, format, err := image.DecodeConfig(strings.NewReader(p.Body))
	if err != nil || format != "jpeg" {
		t.Fatalf("%s is not a JPEG: %v", path, err)
	}
	return cfg.Width, cfg.Height
}

func TestPartsReceiptsSavedWithAJobAreStoredAsSmallUprightJPEGs(t *testing.T) {
	needsVips(t)
	b, accordPage := vehicleWithJobs(t)
	a := b.App()
	oil := job{date: "2026-11-18", spent: "41.37", charged: "89", services: []string{"Oil change"}}
	p := b.PostFiles(accordPage+"/jobs", oil.form(), "parts_receipt",
		sample(t, "wide.jpg", "Parts store.jpg"),
		sample(t, "receipt.png", "scan.png"),
		sample(t, "iphone-portrait.heic", "IMG_0011.HEIC"),
		sample(t, "tagged-sideways.jpg", "Phone photo.jpg"))
	if p.Path != accordPage {
		t.Fatalf("saving a job with parts receipts ended on %s (status %d)", p.Path, p.Status)
	}
	p.Shows(t, "Saved job 1001: Oil change.")
	p.Lacks(t, "Skipped")
	if got := partsReceiptCells(p); len(got) != 1 || got[0] != "4 parts receipts" {
		t.Errorf("the job row's parts receipts read %q, want 4 parts receipts", got)
	}
	files := stored(t, a)
	if len(files) != 4 {
		t.Fatalf("the parts receipts folder holds %q, want four files", files)
	}
	for _, f := range files {
		if !strings.HasSuffix(f, ".jpg") || strings.Contains(f, "IMG") {
			t.Errorf("a parts receipt is stored as %q, want a name the app made ending in .jpg", f)
		}
	}

	panel := b.Get(accordPage + "/jobs/1001/parts-receipts")
	panel.Shows(t, "Parts receipts", "Nov 18, 2026 · Oil change · spent $41.37")
	shown := photos(t, panel)
	// The wide photo shrinks to 2000 pixels across and the small one keeps
	// its size. The iPhone photo and the JPEG are stored sideways with a tag
	// saying so, and come out upright: taller than they are wide. libheif
	// turns the HEIC while reading it, and vipsthumbnail turns the JPEG.
	for name, want := range map[string][2]int{
		"Parts store.jpg": {2000, 1200},
		"scan.png":        {800, 600},
		"IMG_0011.HEIC":   {1500, 2000},
		"Phone photo.jpg": {1200, 2000},
	} {
		path, ok := shown[name]
		if !ok {
			t.Errorf("the job's parts receipts don't show %s; they show %q", name, shown)
			continue
		}
		if w, h := fetchPhoto(t, b, path); w != want[0] || h != want[1] {
			t.Errorf("%s is stored %dx%d, want %dx%d", name, w, h, want[0], want[1])
		}
	}

	// "All jobs" shows the count too.
	if got := partsReceiptCells(b.Get("/vehicles")); len(got) != 1 || got[0] != "4 parts receipts" {
		t.Errorf("All jobs shows the job's parts receipts as %q, want 4 parts receipts", got)
	}
}

// With a job's parts receipts open, "+ Add" on that job's row picks files for
// it, rather than leading to the page already open. "+ Add" on another job
// still opens that job's parts receipts.
func TestAddOnTheOpenJobsRowPicksFiles(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change"}})
	logJob(t, b, accordPage, job{date: "2026-11-19", services: []string{"Wipers"}})
	for _, path := range []string{accordPage + "/jobs/1001/parts-receipts", "/jobs/1001/parts-receipts"} {
		p := b.Get(path)
		if !fileField.MatchString(p.Body) {
			t.Errorf("%s has no file field for the Add on its row to pick with", path)
		}
		cells := addCell.FindAllStringSubmatch(p.Body, -1)
		got := map[string]string{}
		for _, m := range cells {
			got[m[1]] = m[0]
		}
		if pick := `<label class="rc none" for="parts-receipt-file">+ Add</label>`; got[""] != pick {
			t.Errorf("on %s the open job's Add is %q, want %q", path, got[""], pick)
		}
		other := strings.TrimSuffix(path, "1001/parts-receipts") + "1002/parts-receipts"
		if _, ok := got[other]; !ok {
			t.Errorf("on %s the other job's Add doesn't lead to %s; the Adds are %q", path, other, cells)
		}
	}
}

// addCell is "+ Add" in a job row, with where it leads, or "" for none.
var addCell = regexp.MustCompile(`<(?:a|label) class="rc none" (?:href="([^"]*)"|for="[^"]*")>\+ Add</(?:a|label)>`)

// fileField is the file field "+ Add" on the open job's row picks with.
var fileField = regexp.MustCompile(`<input id="parts-receipt-file" class="vh" type="file" name="parts_receipt"`)

// "go run ./cmd/garage -data ./data", as the README has it, gives the app a
// data folder relative to where it started. Photos are stored there all the
// same.
func TestPartsReceiptPhotosAreStoredWhenTheDataFolderIsRelative(t *testing.T) {
	needsVips(t)
	photos := []apptest.File{
		sample(t, "iphone-portrait.heic", "IMG_0011.HEIC"),
		sample(t, "receipt.png", "scan.png"),
	}
	t.Chdir(t.TempDir())
	b := apptest.StartIn(t, "data", clock.NewManual(apptest.Start)).Browser()
	if p := b.SetUp(password, "Main Street Garage"); p.Path != "/vehicles" {
		t.Fatalf("setup ended on %s", p.Path)
	}
	accordPage := addVehicle(t, b, accord).Path
	oil := job{date: "2026-11-18", spent: "41.37", charged: "89", services: []string{"Oil change"}}
	p := b.PostFiles(accordPage+"/jobs", oil.form(), "parts_receipt", photos...)
	p.Shows(t, "Saved job 1001: Oil change.")
	p.Lacks(t, "Skipped")
	if files := stored(t, b.App()); len(files) != 2 {
		t.Errorf("the parts receipts folder holds %q, want both photos", files)
	}
}

func TestARefusedOrUnreadablePartsReceiptIsSkippedAndTheJobIsSaved(t *testing.T) {
	needsVips(t)
	b, accordPage := vehicleWithJobs(t)
	a := b.App()
	broken := apptest.File{Name: "broken.jpg", Content: append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte("not a picture "), 100)...)}
	oil := job{date: "2026-11-18", spent: "41.37", charged: "89", services: []string{"Oil change"}}
	p := b.PostFiles(accordPage+"/jobs", oil.form(), "parts_receipt",
		sample(t, "not-a-photo.jpg", "notes.jpg"),
		sample(t, "over-25-mb.jpg", "huge.jpg"),
		broken,
		sample(t, "receipt.png", "scan.png"))
	if p.Path != accordPage {
		t.Fatalf("saving the job ended on %s (status %d)", p.Path, p.Status)
	}
	p.Shows(t, "Saved job 1001: Oil change.",
		"Skipped notes.jpg: it isn't a JPEG, PNG, HEIC or PDF file.",
		"Skipped huge.jpg: it is over 25 MB.",
		"Skipped broken.jpg: the app couldn't read it as a photo.")
	if got := partsReceiptCells(p); len(got) != 1 || got[0] != "1 parts receipt" {
		t.Errorf("the job row's parts receipts read %q, want the one good file", got)
	}
	if files := stored(t, a); len(files) != 1 {
		t.Errorf("the parts receipts folder holds %q, want only the good file", files)
	}
	// The messages are about that save only.
	b.Get(accordPage).Lacks(t, "Skipped")
}

func TestARefusedJobKeepsNoPartsReceiptsAndAsksForThemAgain(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	a := b.App()
	p := b.PostFiles(accordPage+"/jobs", job{date: "2026-11-18"}.form(), "parts_receipt", sample(t, "receipt.png", "scan.png"))
	if p.Status != http.StatusUnprocessableEntity {
		t.Fatalf("a job with no service got status %d, want 422", p.Status)
	}
	p.Shows(t, "The job needs at least one service. Attach the parts receipts again.")
	if files := stored(t, a); len(files) != 0 {
		t.Errorf("the refused job left %q in the parts receipts folder", files)
	}
}

func TestPartsReceiptsCanBeAddedToASavedJobOpenedAndRemoved(t *testing.T) {
	needsVips(t)
	b, accordPage := vehicleWithJobs(t)
	a := b.App()
	logJob(t, b, accordPage, job{date: "2026-11-18", spent: "41.37", charged: "89", services: []string{"Oil change"}})
	if got := partsReceiptCells(b.Get(accordPage)); len(got) != 1 || got[0] != "+ Add" {
		t.Fatalf("a job with no parts receipts shows %q, want + Add", got)
	}

	// From the row, then adding a photo.
	panelPath := accordPage + "/jobs/1001/parts-receipts"
	panel := b.Get(panelPath)
	panel.Shows(t, "No parts receipts on this job yet.")
	panel = b.PostFiles(panelPath, nil, "parts_receipt", sample(t, "receipt.png", "scan.png"))
	if panel.Path != panelPath {
		t.Fatalf("adding a parts receipt ended on %s (status %d)", panel.Path, panel.Status)
	}
	shown := photos(t, panel)
	if len(shown) != 1 || shown["scan.png"] == "" {
		t.Fatalf("after adding scan.png the job shows %q", shown)
	}

	// Editing the job can attach more.
	edit := job{date: "2026-11-18", spent: "41.37", charged: "89", services: []string{"Oil change"}}
	p := b.PostFiles(accordPage+"/jobs/1001", edit.form(), "parts_receipt", sample(t, "wide.jpg", "Parts store.jpg"))
	if got := partsReceiptCells(p); p.Path != accordPage || len(got) != 1 || got[0] != "2 parts receipts" {
		t.Fatalf("after an edit with a file, %s shows %q, want 2 parts receipts", p.Path, got)
	}

	// One full size.
	id := strings.TrimPrefix(shown["scan.png"], "/parts-receipts/")
	big := b.Get(panelPath + "/" + id)
	big.Shows(t, "← All parts receipts for this job")
	if !strings.Contains(big.Body, `<img src="/parts-receipts/`+id+`" alt="scan.png">`) {
		t.Errorf("the full size page does not show scan.png")
	}

	// Removing asks first.
	ask := b.Get(panelPath + "/" + id + "/remove")
	ask.Shows(t, "Remove the parts receipt scan.png from job 1001? You can't undo this.", "Remove parts receipt")
	if files := stored(t, a); len(files) != 2 {
		t.Fatalf("asking removed a file; the folder holds %q", files)
	}
	panel = b.Post(panelPath+"/"+id+"/remove", nil)
	if panel.Path != panelPath {
		t.Fatalf("removing ended on %s", panel.Path)
	}
	if shown := photos(t, panel); len(shown) != 1 || shown["Parts store.jpg"] == "" {
		t.Errorf("after removing scan.png the job shows %q", shown)
	}
	if files := stored(t, a); len(files) != 1 {
		t.Errorf("after removing one, the parts receipts folder holds %q", files)
	}
	if p := b.Follow("/parts-receipts/" + id); p.Status != http.StatusNotFound {
		t.Errorf("the removed parts receipt still returns %d", p.Status)
	}

	// The same from "All jobs", where Done leads back there.
	panel = b.Get("/jobs/1001/parts-receipts")
	panel.Shows(t, "Nov 18, 2026 on the 2014 Honda Accord · Oil change")
	if !strings.Contains(panel.Body, `<a class="btn pri" href="/vehicles">Done</a>`) {
		t.Errorf("Done on All jobs does not lead back to All jobs")
	}
}

func TestDeletingAJobDeletesItsPartsReceiptFiles(t *testing.T) {
	needsVips(t)
	b, accordPage := vehicleWithJobs(t)
	a := b.App()
	oil := job{date: "2026-11-18", services: []string{"Oil change"}}
	b.PostFiles(accordPage+"/jobs", oil.form(), "parts_receipt", sample(t, "receipt.png", "scan.png"), sample(t, "wide.jpg", "wide.jpg"))
	if files := stored(t, a); len(files) != 2 {
		t.Fatalf("the parts receipts folder holds %q, want two files", files)
	}
	b.Post(accordPage+"/jobs/1001/delete", nil)
	if files := stored(t, a); len(files) != 0 {
		t.Errorf("after deleting the job the parts receipts folder still holds %q", files)
	}
}

func TestABrowserThatIsNotSignedInCannotFetchAPartsReceipt(t *testing.T) {
	needsVips(t)
	b, accordPage := vehicleWithJobs(t)
	oil := job{date: "2026-11-18", services: []string{"Oil change"}}
	b.PostFiles(accordPage+"/jobs", oil.form(), "parts_receipt", sample(t, "receipt.png", "scan.png"))
	path := photos(t, b.Get(accordPage+"/jobs/1001/parts-receipts"))["scan.png"]
	if path == "" {
		t.Fatal("the job shows no parts receipt")
	}
	stranger := b.App().Browser()
	for _, p := range []string{path, accordPage + "/jobs/1001/parts-receipts"} {
		if got := stranger.Follow(p); got.Path != "/signin" || strings.Contains(got.Body, "\xFF\xD8\xFF") {
			t.Errorf("a browser that is not signed in opened %s and ended on %s", p, got.Path)
		}
	}
}

func TestAnArchivedVehiclesPartsReceiptsCanBeOpenedButNotChanged(t *testing.T) {
	needsVips(t)
	b, accordPage := vehicleWithJobs(t)
	oil := job{date: "2026-11-18", services: []string{"Oil change"}}
	b.PostFiles(accordPage+"/jobs", oil.form(), "parts_receipt", sample(t, "receipt.png", "scan.png"))
	archive(t, b, accordPage)

	panelPath := accordPage + "/jobs/1001/parts-receipts"
	panel := b.Get(panelPath)
	panel.Shows(t, "This vehicle is archived, so bring it back to add or remove parts receipts.")
	panel.Lacks(t, "Remove", "Add parts receipts")
	if len(photos(t, panel)) != 1 {
		t.Errorf("the archived vehicle's job does not show its parts receipt")
	}
	p := b.PostFiles(panelPath, nil, "parts_receipt", sample(t, "wide.jpg", "wide.jpg"))
	if p.Status != http.StatusUnprocessableEntity {
		t.Errorf("adding to an archived vehicle's job got status %d, want 422", p.Status)
	}
	if files := stored(t, b.App()); len(files) != 1 {
		t.Errorf("the parts receipts folder holds %q, want only the first file", files)
	}
}

func TestAddingOnlyRefusedFilesToAJobShowsItsPartsReceiptsAgainWithWhy(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change"}})
	panelPath := accordPage + "/jobs/1001/parts-receipts"
	p := b.PostFiles(panelPath, nil, "parts_receipt", sample(t, "not-a-photo.jpg", "notes.jpg"))
	if p.Status != http.StatusUnprocessableEntity || p.Path != panelPath {
		t.Fatalf("adding only a refused file ended on %s with status %d, want the parts receipts and 422", p.Path, p.Status)
	}
	p.Shows(t, "Parts receipts", "Skipped notes.jpg: it isn't a JPEG, PNG, HEIC or PDF file.", "No parts receipts on this job yet.")
	// The message is about that upload only.
	b.Get(panelPath).Lacks(t, "Skipped")
}

func TestAPartsReceiptTheAppCannotStoreIsSkippedAndTheJobIsSaved(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	a := b.App()
	// The app keeps each upload in the computer's temporary folder while it
	// checks it. With that folder gone, the file can't be stored. Linux and
	// macOS read TMPDIR, and Windows reads TMP and TEMP.
	gone := filepath.Join(t.TempDir(), "gone")
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, gone)
	}
	oil := job{date: "2026-11-18", services: []string{"Oil change"}}
	p := b.PostFiles(accordPage+"/jobs", oil.form(), "parts_receipt", sample(t, "receipt.png", "scan.png"))
	if p.Path != accordPage || p.Status != http.StatusOK {
		t.Fatalf("saving the job ended on %s with status %d", p.Path, p.Status)
	}
	p.Shows(t, "Saved job 1001: Oil change.", "Skipped scan.png: the app couldn't store it, so try it again.")
	if files := stored(t, a); len(files) != 0 {
		t.Errorf("the parts receipts folder holds %q", files)
	}
}
