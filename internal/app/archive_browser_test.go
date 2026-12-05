package app_test

import (
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
)

// TestShowArchivedInABrowser checks the "show archived" switch, which runs
// in the browser over the rows on the page, together with the search box.
func TestShowArchivedInABrowser(t *testing.T) {
	ctx := newChrome(t)
	a, b := setUp(t)
	addVehicle(t, b, accord)
	archive(t, b, addVehicle(t, b, f150).Path)

	do := func(steps ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, steps...); err != nil {
			t.Fatal(err)
		}
	}
	shown := func() string {
		t.Helper()
		rows, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`[...document.querySelectorAll(".slist .cust a")].filter(a => a.checkVisibility()).map(a => a.textContent.trim().replace(/\s+/g, " "))`))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(rows, ", ")
	}

	do(
		chromedp.Navigate(a.URL+"/signin"),
		chromedp.SendKeys(chromedp.CSS(`input[name="password"]`), password),
		chromedp.Click(chromedp.CSS(`button[type="submit"]`)),
		chromedp.WaitVisible(chromedp.CSS(`#show-archived`)),
	)
	if got := shown(); got != "2014 Honda Accord" {
		t.Errorf("with the switch off the list shows %q, want only the Accord", got)
	}

	do(chromedp.Click(chromedp.CSS(`#show-archived`)))
	if got, want := shown(), "Ford F-150 archived, 2014 Honda Accord"; got != want {
		t.Errorf("with the switch on the list shows %q, want %q", got, want)
	}

	// The search box keeps to the switch: with it on, an archived vehicle
	// matches, and with it off, it doesn't.
	do(chromedp.SendKeys(chromedp.CSS(`#find`), "dee"))
	if got := shown(); got != "Ford F-150 archived" {
		t.Errorf("searching \"dee\" with the switch on shows %q, want the F-150", got)
	}
	do(chromedp.Click(chromedp.CSS(`#show-archived`)))
	if got := shown(); got != "" {
		t.Errorf("searching \"dee\" with the switch off shows %q, want nothing", got)
	}
	none, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`document.getElementById("find-none").checkVisibility()`))
	if err != nil {
		t.Fatal(err)
	}
	if !none {
		t.Errorf("searching \"dee\" with the switch off does not say \"Nothing matches.\"")
	}
	do(chromedp.SendKeys(chromedp.CSS(`#find`), strings.Repeat(kb.Backspace, 3)))
	if got := shown(); got != "2014 Honda Accord" {
		t.Errorf("with the search cleared and the switch off the list shows %q, want only the Accord", got)
	}
}
