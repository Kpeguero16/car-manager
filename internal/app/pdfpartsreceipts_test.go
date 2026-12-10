package app_test

import (
	"bytes"
	"html"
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

func needsPoppler(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"pdfinfo", "pdftoppm"} {
		if _, err := exec.LookPath(tool); err != nil {
			if os.Getenv("CI") != "" {
				t.Fatalf("CI has no %s to read PDFs", tool)
			}
			t.Skipf("no %s to read PDFs; install poppler-utils", tool)
		}
	}
}

func TestAPDFPartsReceiptKeepsTheOriginalAndItsPagePictures(t *testing.T) {
	needsPoppler(t)
	a := apptest.StartIn(t, filepath.Join(t.TempDir(), "Garage [local]"), clock.NewManual(apptest.Start))
	b := a.Browser()
	b.SetUp(password, "Main Street Garage")
	vehicle := addVehicle(t, b, accord).Path
	pdf := sample(t, "parts-receipt-3-pages.pdf", "Parts store.dat")
	broken := apptest.File{Name: "broken.pdf", Content: []byte("%PDF-1.4\nnot a PDF document")}
	j := job{date: "2026-11-18", spent: "41.37", services: []string{"Oil change"}}
	p := b.PostFiles(vehicle+"/jobs", j.form(), "parts_receipt", pdf, broken)
	p.Shows(t, "Saved job 1001: Oil change.", "Skipped broken.pdf: the app couldn't read it as a PDF.")
	panelPath := vehicle + "/jobs/1001/parts-receipts"
	p = b.Get(panelPath)
	p.Shows(t, pdf.Name)
	p = followLink(t, b, p, "Open PDF", "")
	if p.Header.Get("Content-Type") != "application/pdf" || !bytes.Equal([]byte(p.Body), pdf.Content) {
		t.Fatalf("Open PDF returned status %d and type %s", p.Status, p.Header.Get("Content-Type"))
	}

	files := stored(t, b.App())
	if len(files) != 4 {
		t.Fatalf("the parts receipts folder has %v, want the PDF and three pictures", files)
	}
	for _, file := range files {
		if filepath.Ext(file) == ".pdf" {
			onDisk, err := os.ReadFile(filepath.Join(b.App().DataDir, app.PartsReceiptsFolder, file))
			if err != nil || !bytes.Equal(onDisk, pdf.Content) {
				t.Fatalf("the saved original differs from the upload: %v", err)
			}
		}
	}

	remove := followLink(t, b, b.Get(panelPath), "Remove", "/remove")
	remove.Shows(t, "Remove the parts receipt "+pdf.Name+" from job 1001?")
	b.Post(remove.Path, nil)
	if files := stored(t, b.App()); len(files) != 0 {
		t.Errorf("removing the parts receipt left %v", files)
	}
	if gone := b.Follow(p.Path); gone.Status != http.StatusNotFound {
		t.Errorf("the removed PDF returned status %d", gone.Status)
	}
}

func TestMyRecordsIncludesPartsReceiptsAndLeavesOutPDFPagesAfterTwenty(t *testing.T) {
	needsPoppler(t)
	needsVips(t)
	b, vehicle := vehicleWithJobs(t)
	logJob(t, b, vehicle, job{date: "2026-11-16", services: []string{"Inspection"}})
	logJob(t, b, vehicle, job{date: "2026-11-17", spent: "5", services: []string{"Wiper blades"}})
	b.PostFiles(vehicle+"/jobs/1002/parts-receipts", nil, "parts_receipt", sample(t, "receipt.png", "Wipers.png"))
	j := job{date: "2026-11-18", spent: "41.37", services: []string{"Oil change"}}
	b.PostFiles(vehicle+"/jobs", j.form(), "parts_receipt",
		sample(t, "parts-receipt-23-pages.pdf", "Parts store.pdf"),
		sample(t, "parts-receipt-3-pages.pdf", "Packing slip.pdf"))
	// The 20 pictures of the 23-page PDF are stored data, not only a
	// setting. Read the note on maxPDFPictures in internal/partsreceipts
	// before changing the numbers in this test.
	if files := stored(t, b.App()); len(files) != 26 {
		t.Fatalf("the parts receipts folder has %d files, want 26", len(files))
	}

	export := "/export?vehicle=" + idOf(vehicle)
	myRecords := export + "&printout=my-records"
	p := b.Get(myRecords)
	p.Shows(t, "Include parts receipts", "3 pages were left out.")
	if !strings.Contains(p.Body, `aria-checked="true" name="parts-receipts" value="off"`) {
		t.Fatal("Include parts receipts is off by default")
	}
	_, section, ok := strings.Cut(p.Body, `class="sheet-parts-receipts"`)
	if !ok {
		t.Fatal("My records has no parts receipts section")
	}
	if got := text(section); !strings.Contains(got, "Nov 17, 2026 · Wiper blades · Spent $5.00") ||
		!strings.Contains(got, "Nov 18, 2026 · Oil change · Spent $41.37") || strings.Contains(got, "Inspection") {
		t.Errorf("the parts receipts section reads %q", got)
	}
	pictures := regexp.MustCompile(`<img src="(/parts-receipts/[^"]+)"`).FindAllStringSubmatch(section, -1)
	if len(pictures) != 24 {
		t.Fatalf("My records shows %d pictures, want one photo, 20 PDF pictures and three PDF pictures", len(pictures))
	}
	for _, picture := range pictures {
		path := html.UnescapeString(picture[1])
		w, h := fetchPhoto(t, b, path)
		if strings.Contains(path, "?page=") && (w != 900 || h != 750) {
			t.Errorf("PDF picture %s is %d×%d, want 900×750 at 150 DPI", path, w, h)
		}
	}

	for _, path := range []string{myRecords + "&parts-receipts=off", export, vehicle + "/jobs/1003/customer-receipt"} {
		p := b.Get(path)
		if strings.Contains(p.Body, `class="sheet-parts-receipts"`) || strings.Contains(p.Body, `src="/parts-receipts/`) {
			t.Errorf("%s includes parts receipts", path)
		}
	}

	b.Post(vehicle+"/jobs/1003/delete", nil)
	if files := stored(t, b.App()); len(files) != 1 {
		t.Errorf("deleting the job left %d files, want only the photo on the other job", len(files))
	}
}

func TestAPDFPartsReceiptAccepts25MBAndRefusesOneByteMore(t *testing.T) {
	needsPoppler(t)
	b, vehicle := vehicleWithJobs(t)
	pdf := sample(t, "parts-receipt-3-pages.pdf", "At the limit.pdf")
	// Pad before startxref so the PDF's object offsets stay valid and the
	// cross-reference pointer remains at the end.
	tail := bytes.LastIndex(pdf.Content, []byte("startxref"))
	atLimit := make([]byte, 25<<20)
	copy(atLimit, pdf.Content[:tail])
	end := len(atLimit) - len(pdf.Content[tail:])
	for i := tail; i < end; i++ {
		atLimit[i] = '\n'
	}
	copy(atLimit[end:], pdf.Content[tail:])
	over := apptest.File{Name: "Over the limit.pdf", Content: append(atLimit, '\n')}
	pdf.Content = atLimit

	j := job{date: "2026-11-18", services: []string{"Oil change"}}
	b.PostFiles(vehicle+"/jobs", j.form(), "parts_receipt", pdf, over).
		Shows(t, "Saved job 1001: Oil change.", "Skipped Over the limit.pdf: it is over 25 MB.")
	panel := b.Get(vehicle + "/jobs/1001/parts-receipts")
	panel.Shows(t, pdf.Name)
	panel.Lacks(t, over.Name)
	if files := stored(t, b.App()); len(files) != 4 {
		t.Errorf("the parts receipts folder has %d files, want only the accepted PDF and its three pictures", len(files))
	}
}
