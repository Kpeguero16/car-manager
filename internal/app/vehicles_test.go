package app_test

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"garage/internal/apptest"
)

// vehicle is the vehicle form as the mechanic fills it in.
type vehicle struct {
	year, make, model, customer, plate, vin string
}

func (v vehicle) form() url.Values {
	return url.Values{
		"year": {v.year}, "make": {v.make}, "model": {v.model},
		"customer": {v.customer}, "plate": {v.plate}, "vin": {v.vin},
	}
}

var (
	accord = vehicle{"2014", "Honda", "Accord", "Marcus Bell", "KLM-4821", "1HGCR2F3XEA104922"}
	tacoma = vehicle{"2008", "Toyota", "Tacoma", "Marcus Bell", "8XJ-2204", ""}
	f150   = vehicle{"", "Ford", "F-150", "Dee Rowan", "", ""}
)

// addVehicle fills in the new vehicle form and saves it.
func addVehicle(t *testing.T, b *apptest.Browser, v vehicle) apptest.Page {
	t.Helper()
	return b.Post("/vehicles", v.form())
}

// group is one customer in the vehicle list, with the names of the vehicles
// under it, in the order the list shows them.
type group struct {
	customer string
	vehicles []string
}

var (
	listItem = regexp.MustCompile(`(?s)<h3 class="sgrp">(.*?)</h3>|<a class="srow[^"]*" href="/vehicles/\d+"[^>]*>(.*?)</a>`)
	anyTag   = regexp.MustCompile(`<[^>]*>`)
)

// vehicleList reads the vehicle list on the left of "Vehicles & jobs".
func vehicleList(t *testing.T, p apptest.Page) []group {
	t.Helper()
	var groups []group
	for _, m := range listItem.FindAllStringSubmatch(p.Body, -1) {
		text := func(s string) string {
			return strings.Join(strings.Fields(html.UnescapeString(anyTag.ReplaceAllString(s, " "))), " ")
		}
		if m[1] != "" {
			groups = append(groups, group{customer: text(m[1])})
			continue
		}
		if len(groups) == 0 {
			t.Fatalf("the vehicle %q is listed under no customer", text(m[2]))
		}
		groups[len(groups)-1].vehicles = append(groups[len(groups)-1].vehicles, text(m[2]))
	}
	return groups
}

func sameList(got, want []group) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i].customer != want[i].customer || strings.Join(got[i].vehicles, "|") != strings.Join(want[i].vehicles, "|") {
			return false
		}
	}
	return true
}

func TestAddingAVehicleListsItUnderItsCustomerAndOpensIt(t *testing.T) {
	_, b := setUp(t)
	empty := b.Get("/vehicles")
	empty.Shows(t, "No vehicles yet.", "+ New vehicle")

	form := b.Get("/vehicles/new")
	form.Shows(t, "New vehicle", "Year", "Make", "Model", "Customer", "Plate (optional)", "VIN (optional)", "Save vehicle")

	p := addVehicle(t, b, accord)
	if p.Status != http.StatusOK || !regexp.MustCompile(`^/vehicles/\d+$`).MatchString(p.Path) {
		t.Fatalf("saving ended on %s with status %d, want the new vehicle's page", p.Path, p.Status)
	}
	p.Shows(t, "2014 Honda Accord", "Marcus Bell · KLM-4821", "Edit")
	if got, want := vehicleList(t, p), []group{{"Marcus Bell", []string{"2014 Honda Accord"}}}; !sameList(got, want) {
		t.Errorf("the vehicle list is %v, want %v", got, want)
	}
	if !strings.Contains(p.Body, `<a class="srow on" href="`+p.Path+`"`) {
		t.Errorf("the list does not mark the open vehicle as picked")
	}

	// Year, plate and VIN are optional, and a vehicle without a plate has a
	// heading with only its customer.
	p = addVehicle(t, b, f150)
	if !regexp.MustCompile(`^/vehicles/\d+$`).MatchString(p.Path) {
		t.Fatalf("saving a vehicle with no year, plate or VIN ended on %s", p.Path)
	}
	p.Shows(t, "Ford F-150", "Dee Rowan")
	p.Lacks(t, "Dee Rowan ·")

	// The list keeps both after a fresh visit.
	if got := vehicleList(t, b.Get("/vehicles")); len(got) != 2 {
		t.Errorf("the vehicle list is %v, want two customers", got)
	}
}

func TestSavingAnIncompleteVehicleNamesTheMissingField(t *testing.T) {
	for _, tc := range []struct {
		name    string
		vehicle vehicle
		message string
	}{
		{"no make", vehicle{"2014", "", "Accord", "Marcus Bell", "KLM-4821", ""}, "The vehicle needs a make."},
		{"no model", vehicle{"2014", "Honda", "", "Marcus Bell", "KLM-4821", ""}, "The vehicle needs a model."},
		{"no customer", vehicle{"2014", "Honda", "Accord", "  ", "KLM-4821", ""}, "The vehicle needs a customer."},
		{"nothing", vehicle{}, "The vehicle needs a make, a model and a customer."},
		{"a year that is not a year", vehicle{"14", "Honda", "Accord", "Marcus Bell", "", ""}, "Type the year as four digits, like 2014, or leave it blank."},
		{"a year with a leading zero", vehicle{"0123", "Honda", "Accord", "Marcus Bell", "", ""}, "Type the year as four digits, like 2014, or leave it blank."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, b := setUp(t)
			p := addVehicle(t, b, tc.vehicle)
			if p.Status != http.StatusUnprocessableEntity || p.Path != "/vehicles" {
				t.Fatalf("ended on %s with status %d, want the form again with 422", p.Path, p.Status)
			}
			p.Shows(t, "New vehicle", tc.message)
			// The form keeps what was typed.
			for _, typed := range []string{tc.vehicle.year, tc.vehicle.make, tc.vehicle.model, tc.vehicle.plate} {
				if typed != "" && !strings.Contains(p.Body, `value="`+typed+`"`) {
					t.Errorf("the form lost %q", typed)
				}
			}
			if got := vehicleList(t, b.Get("/vehicles")); len(got) != 0 {
				t.Errorf("the incomplete vehicle was saved: the list is %v", got)
			}
		})
	}
}

func TestNamesThatDifferOnlyByCapitalsOrSurroundingSpacesFormOneGroup(t *testing.T) {
	_, b := setUp(t)
	addVehicle(t, b, f150)
	oldest := addVehicle(t, b, vehicle{"", "Honda", "Accord", "marcus bell", "", ""}).Path
	addVehicle(t, b, vehicle{"", "Toyota", "Tacoma", "  MARCUS BELL ", "", ""})
	addVehicle(t, b, vehicle{"", "Jeep", "Wrangler", "Marcus Bell", "", ""})
	// Spaces inside the name still count, so this is another customer.
	addVehicle(t, b, vehicle{"", "BMW", "328i", "Marcus  Bell", "", ""})

	got := vehicleList(t, b.Get("/vehicles"))
	want := []group{
		{"Dee Rowan", []string{"Ford F-150"}},
		{"Marcus Bell", []string{"BMW 328i"}},
		{"marcus bell", []string{"Honda Accord", "Toyota Tacoma", "Jeep Wrangler"}},
	}
	if !sameList(got, want) {
		t.Errorf("the vehicle list is\n%v\nwant\n%v", got, want)
	}

	// The group shows the name on its oldest vehicle, so fixing the capitals
	// there renames the group.
	got = vehicleList(t, b.Post(oldest, vehicle{"", "Honda", "Accord", "Marcus Bell", "", ""}.form()))
	if len(got) != 3 || got[2].customer != "Marcus Bell" || len(got[2].vehicles) != 3 {
		t.Errorf("after fixing the oldest vehicle's capitals the list is %v", got)
	}
}

func TestTheCustomerFieldSuggestsNamesAlreadyTyped(t *testing.T) {
	_, b := setUp(t)
	if strings.Contains(b.Get("/vehicles/new").Body, "<option") {
		t.Errorf("with no vehicles the customer field already suggests names")
	}
	addVehicle(t, b, accord)
	addVehicle(t, b, vehicle{"", "Toyota", "Tacoma", "MARCUS BELL", "", ""})
	addVehicle(t, b, f150)

	p := b.Get("/vehicles/new")
	if !strings.Contains(p.Body, `list="customers"`) {
		t.Fatalf("the customer field has no list of suggestions")
	}
	suggestions := regexp.MustCompile(`(?s)<datalist id="customers">(.*?)</datalist>`).FindStringSubmatch(p.Body)
	if suggestions == nil {
		t.Fatalf("the page has no list of customer names")
	}
	got := regexp.MustCompile(`<option value="([^"]*)">`).FindAllStringSubmatch(suggestions[1], -1)
	var names []string
	for _, m := range got {
		names = append(names, m[1])
	}
	if strings.Join(names, "|") != "Dee Rowan|Marcus Bell" {
		t.Errorf("the customer field suggests %q, want Dee Rowan and Marcus Bell once each", names)
	}
}

func TestEditChangesEveryFieldAndTheListRegroups(t *testing.T) {
	_, b := setUp(t)
	addVehicle(t, b, accord)
	p := addVehicle(t, b, tacoma)
	tacomaPage := p.Path

	edit := b.Get(tacomaPage + "/edit")
	edit.Shows(t, "Edit vehicle", "Save vehicle", "Cancel")
	for _, typed := range []string{"2008", "Toyota", "Tacoma", "Marcus Bell", "8XJ-2204"} {
		if !strings.Contains(edit.Body, `value="`+typed+`"`) {
			t.Errorf("the edit form does not hold %q", typed)
		}
	}

	// The vehicle changed hands, and the mechanic fixes the rest while there.
	changed := vehicle{"2009", "Toyota", "Tacoma TRD", "Dee Rowan", "TRD-0001", "5TETX22N58Z512644"}
	p = b.Post(tacomaPage, changed.form())
	if p.Path != tacomaPage || p.Status != http.StatusOK {
		t.Fatalf("saving the edit ended on %s with status %d, want %s", p.Path, p.Status, tacomaPage)
	}
	p.Shows(t, "2009 Toyota Tacoma TRD", "Dee Rowan · TRD-0001")
	want := []group{
		{"Dee Rowan", []string{"2009 Toyota Tacoma TRD"}},
		{"Marcus Bell", []string{"2014 Honda Accord"}},
	}
	if got := vehicleList(t, p); !sameList(got, want) {
		t.Errorf("after the edit the list is %v, want %v", got, want)
	}
	edit = b.Get(tacomaPage + "/edit")
	if !strings.Contains(edit.Body, `value="5TETX22N58Z512644"`) {
		t.Errorf("the edit did not keep the VIN")
	}

	// Clearing the optional fields is allowed, and clearing a required one
	// names it and changes nothing.
	p = b.Post(tacomaPage, vehicle{"", "Toyota", "Tacoma", "Dee Rowan", "", ""}.form())
	p.Shows(t, "Toyota Tacoma")
	p.Lacks(t, "2009", "TRD")
	p = b.Post(tacomaPage, vehicle{"", "Toyota", "Tacoma", "", "", ""}.form())
	if p.Status != http.StatusUnprocessableEntity {
		t.Errorf("an edit with no customer got status %d, want 422", p.Status)
	}
	p.Shows(t, "Edit vehicle", "The vehicle needs a customer.")
	b.Get(tacomaPage).Shows(t, "Dee Rowan")
}

func TestAVehicleThatDoesNotExistIsNotFound(t *testing.T) {
	_, b := setUp(t)
	for _, path := range []string{"/vehicles/1", "/vehicles/1/edit", "/vehicles/x"} {
		if p := b.Get(path); p.Status != http.StatusNotFound {
			t.Errorf("GET %s got status %d, want 404", path, p.Status)
		}
	}
	if p := b.Post("/vehicles/1", accord.form()); p.Status != http.StatusNotFound {
		t.Errorf("editing a vehicle that does not exist got status %d, want 404", p.Status)
	}
	if got := vehicleList(t, b.Get("/vehicles")); len(got) != 0 {
		t.Errorf("editing a vehicle that does not exist added one: %v", got)
	}
}

func TestTheVehiclePagesUseTheGlossarysWords(t *testing.T) {
	_, b := setUp(t)
	pages := []apptest.Page{b.Get("/vehicles"), b.Get("/vehicles/new"), addVehicle(t, b, vehicle{})}
	p := addVehicle(t, b, accord)
	pages = append(pages, p, b.Get(p.Path+"/edit"), b.Get("/vehicles"))
	avoided := regexp.MustCompile(`(?i)\b(cars?|autos?|owners?|clients?|accounts?)\b`)
	for _, p := range pages {
		if w := avoided.FindString(p.Text()); w != "" {
			t.Errorf("%s says %q. It shows:\n%s", p.Path, w, p.Text())
		}
		// The search box and its placeholder are attributes, so check the
		// page's source too.
		if w := avoided.FindString(p.Body); w != "" {
			t.Errorf("the source of %s says %q", p.Path, w)
		}
	}
}
