package app_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"garage/internal/apptest"
)

// archive presses "Archive" on the vehicle page at vehiclePath.
func archive(t *testing.T, b *apptest.Browser, vehiclePath string) apptest.Page {
	t.Helper()
	return b.Post(vehiclePath+"/archive", nil)
}

var listRow = regexp.MustCompile(`(?s)<h3 class="sgrp">(.*?)</h3>|<a class="srow[^"]*" href="/vehicles/\d+"([^>]*)>(.*?)</a>`)

// shownList reads the vehicle list as the mechanic sees it with "show
// archived" off: rows the page hides are left out, and so is a customer with
// no row left. A row marked as archived ends in "archived".
func shownList(t *testing.T, p apptest.Page) []group {
	t.Helper()
	var groups []group
	for _, m := range listRow.FindAllStringSubmatch(p.Body, -1) {
		if m[1] != "" {
			groups = append(groups, group{customer: text(m[1])})
			continue
		}
		if strings.Contains(m[2], " hidden") {
			continue
		}
		last := &groups[len(groups)-1]
		last.vehicles = append(last.vehicles, text(m[3]))
	}
	var shown []group
	for _, g := range groups {
		if len(g.vehicles) > 0 {
			shown = append(shown, g)
		}
	}
	return shown
}

func TestArchiveTakesAVehicleOffTheList(t *testing.T) {
	_, b := setUp(t)
	addVehicle(t, b, accord)
	tacomaPage := addVehicle(t, b, tacoma).Path
	f150Page := addVehicle(t, b, f150).Path

	p := archive(t, b, tacomaPage)
	if p.Status != http.StatusOK || p.Path != "/vehicles" {
		t.Fatalf("archiving ended on %s with status %d, want /vehicles", p.Path, p.Status)
	}
	want := []group{{"Dee Rowan", []string{"Ford F-150"}}, {"Marcus Bell", []string{"2014 Honda Accord"}}}
	if got := shownList(t, p); !sameList(got, want) {
		t.Errorf("after archiving the Tacoma the list shows %v, want %v", got, want)
	}

	// A customer whose only vehicle is archived leaves the list too.
	archive(t, b, f150Page)
	want = []group{{"Marcus Bell", []string{"2014 Honda Accord"}}}
	if got := shownList(t, b.Get("/vehicles")); !sameList(got, want) {
		t.Errorf("after archiving the F-150 the list shows %v, want %v", got, want)
	}
}

func TestShowArchivedFindsAnArchivedVehicleMarkedAsArchived(t *testing.T) {
	_, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	f150Page := addVehicle(t, b, f150).Path
	if strings.Contains(b.Get("/vehicles").Body, `id="show-archived"`) {
		t.Errorf("with nothing archived the list offers \"show archived\"")
	}

	archive(t, b, f150Page)
	p := b.Get("/vehicles")
	if !strings.Contains(p.Body, `<input type="checkbox" id="show-archived"> Show archived`) {
		t.Errorf("the list has no \"show archived\" switch, off")
	}
	// The page holds the archived vehicle, marked, for the switch to show.
	want := []group{{"Dee Rowan", []string{"Ford F-150 archived"}}, {"Marcus Bell", []string{"2014 Honda Accord"}}}
	if got := vehicleList(t, p); !sameList(got, want) {
		t.Errorf("with the switch on the list would show %v, want %v", got, want)
	}

	// Opening the archived vehicle starts the switch on, so the list shows
	// the open vehicle.
	p = b.Get(f150Page)
	if !strings.Contains(p.Body, `id="show-archived" checked`) {
		t.Errorf("an archived vehicle's page starts the switch off")
	}
	if got := shownList(t, p); !sameList(got, want) {
		t.Errorf("an archived vehicle's page lists %v, want %v", got, want)
	}
	if strings.Contains(b.Get(accordPage).Body, `id="show-archived" checked`) {
		t.Errorf("an active vehicle's page starts the switch on")
	}
}

func TestAnArchivedVehicleOpensWithItsJobsAndTakesNoNewOnes(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	logJob(t, b, accordPage, job{date: "2026-11-03", services: []string{"Oil change"}, odometer: "84250", spent: "12.50", charged: "45"})
	archive(t, b, accordPage)

	p := b.Get(accordPage)
	p.Shows(t, "2014 Honda Accord archived", "Marcus Bell · KLM-4821 · 84,250 mi", "Bring back",
		"This vehicle is archived, so it takes no new jobs.")
	p.Lacks(t, "Add job", "Archive")
	want := []jobRow{{date: "Nov 3, 2026", work: "Oil change", odometer: "84,250", spent: "$12.50", charged: "$45.00", profit: "+$32.50"}}
	if got := jobRows(t, p); !sameRows(got, want) {
		t.Errorf("the archived vehicle lists %v, want %v", got, want)
	}

	// A job sent anyway, from a page opened before the archive, is refused.
	p = logJob(t, b, accordPage, job{date: "2026-11-21", services: []string{"Inspection"}, charged: "50"})
	if p.Status != http.StatusUnprocessableEntity {
		t.Errorf("a job on the archived vehicle got status %d, want 422", p.Status)
	}
	p.Shows(t, "This vehicle is archived, so bring it back to log a job on it.")
	if strings.Contains(p.Body, `id="job-form"`) {
		t.Errorf("the refusal offers the job form again")
	}
	if got := jobRows(t, b.Get(accordPage)); !sameRows(got, want) {
		t.Errorf("the refused job was saved: the vehicle lists %v", got)
	}
}

func TestAllJobsLeavesAnArchivedVehicleOutOfThePickerAndRefusesItsJobs(t *testing.T) {
	_, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	addVehicle(t, b, f150)
	archive(t, b, accordPage)

	if got := pickerOptions(t, b.Get("/vehicles")); got != "Choose… Ford F-150 + New vehicle…" {
		t.Errorf("the picker offers %q, want only the F-150", got)
	}

	p := logJobOnAllJobs(t, b, idOf(accordPage), job{date: "2026-11-21", services: []string{"Inspection"}, charged: "50"})
	if p.Status != http.StatusUnprocessableEntity {
		t.Errorf("a job on the archived vehicle got status %d, want 422", p.Status)
	}
	p.Shows(t, "This vehicle is archived, so bring it back to log a job on it.")
	if !strings.Contains(p.Body, `<select name="vehicle" id="vehicle" autofocus>`) {
		t.Errorf("the cursor is not in the picker")
	}
	if rows := allJobsRows(t, b.Get("/vehicles")); rows != nil {
		t.Errorf("the refused job was saved: %v", rows)
	}
}

func TestABroughtBackVehicleReturnsToTheListAndTakesJobsAgain(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	archive(t, b, accordPage)

	p := b.Post(accordPage+"/bring-back", nil)
	if p.Status != http.StatusOK || p.Path != accordPage {
		t.Fatalf("bringing it back ended on %s with status %d, want %s", p.Path, p.Status, accordPage)
	}
	p.Shows(t, "Add job", "Archive")
	p.Lacks(t, "archived", "Bring back")
	want := []group{{"Marcus Bell", []string{"2014 Honda Accord"}}}
	if got := shownList(t, p); !sameList(got, want) {
		t.Errorf("after bringing it back the list shows %v, want %v", got, want)
	}

	logJob(t, b, accordPage, job{date: "2026-11-21", services: []string{"Inspection"}, charged: "50"})
	if got := jobRows(t, b.Get(accordPage)); len(got) != 1 || got[0].work != "Inspection" {
		t.Errorf("the brought back vehicle lists %v, want the inspection", got)
	}
	if got := pickerOptions(t, b.Get("/vehicles")); got != "Choose… 2014 Honda Accord + New vehicle…" {
		t.Errorf("the picker on All jobs offers %q, want the Accord", got)
	}
}

// pickerOptions is the text of the vehicle picker on "All jobs".
func pickerOptions(t *testing.T, p apptest.Page) string {
	t.Helper()
	picker := regexp.MustCompile(`(?s)<select name="vehicle"[^>]*>(.*?)</select>`).FindStringSubmatch(p.Body)
	if picker == nil {
		t.Fatalf("%s has no vehicle picker", p.Path)
	}
	return text(picker[1])
}

func TestAllJobsCountsAnArchivedVehiclesJobs(t *testing.T) {
	_, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	f150Page := addVehicle(t, b, f150).Path
	logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change"}, spent: "41.37", charged: "95"})
	logJob(t, b, f150Page, job{date: "2026-11-03", services: []string{"Wiper blades"}, spent: "18.40", charged: "35"})
	archive(t, b, accordPage)

	p := b.Get("/vehicles")
	sameLines(t, "the list on All jobs", allJobsRows(t, p), []string{
		"November 2026 · 2 jobs | $59.77 | $130.00 | +$70.23",
		"Nov 18 | 2014 Honda Accord · Marcus Bell | Oil change | $41.37 | $95.00 | +$53.63",
		"Nov 3 | Ford F-150 · Dee Rowan | Wiper blades | $18.40 | $35.00 | +$16.60",
	})
	if got, want := allJobsTotals(t, p), "All jobs · 2 Spent $59.77 Charged $130.00 Profit +$70.23"; got != want {
		t.Errorf("the totals read %q, want %q", got, want)
	}
	if !regexp.MustCompile(`>All jobs <span[^>]*>2</span>`).MatchString(p.Body) {
		t.Errorf("\"All jobs\" in the vehicle list does not count 2 jobs")
	}
}

func TestDeleteAsksFirstAndRemovesAVehicleWithNoJobs(t *testing.T) {
	_, b := setUp(t)
	addVehicle(t, b, accord)
	f150Page := addVehicle(t, b, f150).Path

	p := b.Get(f150Page)
	if !strings.Contains(p.Body, `href="`+f150Page+`/delete">Delete</a>`) {
		t.Fatalf("a vehicle with no jobs offers no Delete")
	}
	ask := b.Get(f150Page + "/delete")
	ask.Shows(t, "Delete the Ford F-150?", "Deleting it can't be undone.", "Cancel", "Delete vehicle")
	if got := len(vehicleList(t, ask)); got != 2 {
		t.Fatalf("asking deleted the vehicle: the list has %d customers", got)
	}

	p = b.Post(f150Page+"/delete", nil)
	if p.Status != http.StatusOK || p.Path != "/vehicles" {
		t.Fatalf("deleting ended on %s with status %d, want /vehicles", p.Path, p.Status)
	}
	want := []group{{"Marcus Bell", []string{"2014 Honda Accord"}}}
	if got := vehicleList(t, p); !sameList(got, want) {
		t.Errorf("after the delete the list is %v, want %v", got, want)
	}
	if p := b.Get(f150Page); p.Status != http.StatusNotFound {
		t.Errorf("the deleted vehicle's page got status %d, want 404", p.Status)
	}

	// An archived vehicle with no jobs can be deleted too.
	tacomaPage := addVehicle(t, b, tacoma).Path
	archive(t, b, tacomaPage)
	if !strings.Contains(b.Get(tacomaPage).Body, `href="`+tacomaPage+`/delete">Delete</a>`) {
		t.Errorf("an archived vehicle with no jobs offers no Delete")
	}
	b.Post(tacomaPage+"/delete", nil)
	if p := b.Get(tacomaPage); p.Status != http.StatusNotFound {
		t.Errorf("the deleted archived vehicle's page got status %d, want 404", p.Status)
	}
}

func TestDeleteIsRefusedForAVehicleWithJobs(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	logJob(t, b, accordPage, job{date: "2026-11-03", services: []string{"Oil change"}, charged: "45"})

	if strings.Contains(b.Get(accordPage).Body, accordPage+`/delete"`) {
		t.Errorf("a vehicle with jobs offers Delete")
	}
	b.Get(accordPage+"/delete").Shows(t, "This vehicle has jobs, so it can't be deleted.")

	p := b.Post(accordPage+"/delete", nil)
	if p.Status != http.StatusUnprocessableEntity {
		t.Errorf("deleting a vehicle with jobs got status %d, want 422", p.Status)
	}
	p.Shows(t, "This vehicle has jobs, so it can't be deleted.")
	p.Lacks(t, "Delete vehicle")
	if got := jobRows(t, b.Get(accordPage)); len(got) != 1 {
		t.Errorf("after the refused delete the vehicle lists %v", got)
	}
}

func TestArchiveBringBackAndDeleteOnAVehicleThatDoesNotExistAreNotFound(t *testing.T) {
	_, b := setUp(t)
	for _, path := range []string{"/vehicles/1/archive", "/vehicles/1/bring-back", "/vehicles/1/delete"} {
		if p := b.Post(path, nil); p.Status != http.StatusNotFound {
			t.Errorf("POST %s got status %d, want 404", path, p.Status)
		}
	}
	if p := b.Get("/vehicles/1/delete"); p.Status != http.StatusNotFound {
		t.Errorf("GET /vehicles/1/delete got status %d, want 404", p.Status)
	}
}

func TestAnArchivedVehiclesJobsCannotBeEditedOrDeleted(t *testing.T) {
	b, accordPage := vehicleWithJobs(t)
	tacomaPage := addVehicle(t, b, tacoma).Path
	logJob(t, b, accordPage, job{date: "2026-11-18", services: []string{"Oil change"}, spent: "10", charged: "40"})
	logJob(t, b, tacomaPage, job{date: "2026-11-19", services: []string{"Inspection"}, charged: "50"})

	// A job page shows its vehicle's heading as the vehicle page does.
	p := b.Get(accordPage + "/jobs/1001/edit")
	if strings.Contains(p.Body, `href="`+accordPage+`/delete"`) {
		t.Errorf("editing a job offers to delete its vehicle, which has jobs")
	}

	archive(t, b, accordPage)
	for _, page := range []string{accordPage, "/vehicles"} {
		if body := b.Get(page).Body; strings.Contains(body, "/jobs/1001/edit") || strings.Contains(body, "/jobs/1001/delete") {
			t.Errorf("%s offers Edit or Delete on a job of an archived vehicle", page)
		}
	}
	if !strings.Contains(b.Get("/vehicles").Body, "/jobs/1002/edit") {
		t.Errorf("All jobs has no Edit on the other vehicle's job")
	}

	// A page opened before the archive still links to the forms. They say
	// why with no form to send, and the server refuses each change.
	refused := "This job's vehicle is archived, so bring it back to change the job."
	b.Get(accordPage+"/jobs/1001/edit").Shows(t, refused, "archived", "Bring back")
	for _, page := range []string{accordPage + "/jobs/1001/edit", "/jobs/1001/edit", accordPage + "/jobs/1001/delete", "/jobs/1001/delete"} {
		p := b.Get(page)
		p.Shows(t, refused)
		if strings.Contains(p.Body, `id="job-form"`) {
			t.Errorf("%s offers a form that can only be refused", page)
		}
	}
	changed := job{date: "2026-11-18", services: []string{"Oil change"}, spent: "10", charged: "99"}.form()
	moved := job{date: "2026-11-18", services: []string{"Oil change"}, spent: "10", charged: "40"}.form()
	moved.Set("vehicle", idOf(tacomaPage))
	// The edit form on "All jobs" can't show the archived vehicle in its
	// picker, so it is sent with none picked.
	unpicked := job{date: "2026-11-18", services: []string{"Oil change"}, spent: "10", charged: "40"}.form()
	unpicked.Set("vehicle", "")
	undated := job{services: []string{"Oil change"}, spent: "10", charged: "40"}.form()
	for _, try := range []struct {
		path string
		form url.Values
	}{
		{accordPage + "/jobs/1001", changed},
		{"/jobs/1001", moved},
		{"/jobs/1001", unpicked},
		{accordPage + "/jobs/1001", undated},
		{accordPage + "/jobs/1001/delete", nil},
		{"/jobs/1001/delete", nil},
	} {
		p := b.Post(try.path, try.form)
		if p.Status != http.StatusUnprocessableEntity {
			t.Errorf("POST %s gave status %d, want %d", try.path, p.Status, http.StatusUnprocessableEntity)
		}
		p.Shows(t, refused)
		if strings.Contains(p.Body, `id="job-form"`) {
			t.Errorf("the refusal of POST %s offers a form that can only be refused", try.path)
		}
	}
	want := []jobRow{{"Nov 18, 2026", "Oil change", "", "$10.00", "$40.00", "+$30.00", false}}
	if got := jobRows(t, b.Get(accordPage)); !sameRows(got, want) {
		t.Errorf("after the refused changes the Accord lists %v, want %v", got, want)
	}

	// Nor can a job move onto an archived vehicle.
	onto := job{date: "2026-11-19", services: []string{"Inspection"}, charged: "50"}.form()
	onto.Set("vehicle", idOf(accordPage))
	p = b.Post("/jobs/1002", onto)
	if p.Status != http.StatusUnprocessableEntity {
		t.Errorf("moving a job onto the archived Accord gave status %d", p.Status)
	}
	p.Shows(t, "This vehicle is archived, so bring it back to log a job on it.")
	if got := pickedVehicle(t, p); got != "" || !strings.Contains(p.Body, `id="vehicle" autofocus`) {
		t.Errorf("after the refused move the picker shows %q and has no cursor, want none and the cursor", got)
	}
	if got := jobRows(t, b.Get(tacomaPage)); len(got) != 1 {
		t.Errorf("the Tacoma lists %v, want its inspection", got)
	}

	// Brought back, its jobs can change again.
	b.Post(accordPage+"/bring-back", nil)
	p = editJob(t, b, b.Get(accordPage), 1001, job{date: "2026-11-18", services: []string{"Oil change"}, spent: "10", charged: "99"})
	p.Shows(t, "Saved job 1001: Oil change.")
	p = b.Post(jobFormAction(t, openJobLink(t, b, p, 1001, "Delete")), nil)
	p.Shows(t, "Deleted job 1001.", "Nothing logged for this vehicle yet.")
}
