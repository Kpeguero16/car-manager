package app_test

import (
	"net/http"
	"strings"
	"testing"
)

// Saving a job that already has a removed service isn't typing its name, so
// the service stays off the price list and keeps its amounts. Adding it to a
// job, new or edited, brings it back with those amounts.
func TestOnlyAddingARemovedServiceToAJobBringsItBack(t *testing.T) {
	for _, how := range []string{"new", "edited"} {
		t.Run(how, func(t *testing.T) {
			b, accordPage := hiddenOilChange(t)
			p := logJob(t, b, accordPage, job{date: "2026-11-21", services: []string{"Tire rotation"}, charged: "30"})

			p = editJob(t, b, p, 1001, job{date: "2026-11-20", services: []string{"Oil change"}, spent: "40", charged: "90", note: "Drain plug was loose"})
			if p.Status != http.StatusOK || p.Path != accordPage {
				t.Fatalf("saving the edit ended on %s with status %d, want %s", p.Path, p.Status, accordPage)
			}
			if got := strings.Join(priceList(t, p), "|"); got != "Tire rotation 0.00 30.00" {
				t.Errorf("after the edit the job form suggests %q", got)
			}
			if got := strings.Join(removedServices(t, p), "|"); got != "Oil change 38.00 85.00" {
				t.Errorf("after the edit the job form knows the removed services %q", got)
			}
			if _, rows := prices(t, b.Get("/prices")); strings.Join(rows, "\n") != "Tire rotation | 30.00 | 0.00 | +$30.00" {
				t.Errorf("after the edit the price list is %v", rows)
			}

			added := job{date: "2026-11-21", services: []string{"Tire rotation", "oil change"}, spent: "1", charged: "2"}
			if how == "new" {
				logJob(t, b, accordPage, added)
			} else {
				editJob(t, b, b.Get(accordPage), 1002, added)
			}
			_, rows := prices(t, b.Get("/prices"))
			if got, want := strings.Join(rows, "\n"), "Oil change | 85.00 | 38.00 | +$47.00\nTire rotation | 30.00 | 0.00 | +$30.00"; got != want {
				t.Errorf("after adding it to a %s job the price list is\n%s\nwant\n%s", how, got, want)
			}
		})
	}
}
