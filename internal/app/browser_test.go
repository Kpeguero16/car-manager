package app_test

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"garage/internal/apptest"
)

// newChrome opens a tab in headless Chrome for the length of the test. With
// no Chrome on the computer the test is skipped, except in CI, where it
// fails.
func newChrome(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	ctx, cancelAlloc := chromedp.NewExecAllocator(ctx, chromedp.DefaultExecAllocatorOptions[:]...)
	t.Cleanup(cancelAlloc)
	ctx, cancelTab := chromedp.NewContext(ctx)
	t.Cleanup(cancelTab)
	if err := chromedp.Do(ctx); err != nil {
		if os.Getenv("CI") == "" {
			t.Skipf("no headless Chrome to run: %v", err)
		}
		t.Fatalf("start headless Chrome: %v", err)
	}
	return ctx
}

// TestInABrowserFromAnEmptyApp runs one flow from an empty app, the way the
// mechanic would: set up, sign out and in again, add vehicles, find one and
// log jobs on it.
func TestInABrowserFromAnEmptyApp(t *testing.T) {
	ctx := newChrome(t)
	a := apptest.New(t)

	// Record every request the pages make, to check that none leaves the app.
	var mu sync.Mutex
	var requests []string
	if err := chromedp.Listen(ctx, func(ev any) {
		if ev, ok := ev.(*network.EventRequestWillBeSent); ok {
			mu.Lock()
			requests = append(requests, ev.Request.URL)
			mu.Unlock()
		}
	}); err != nil {
		t.Fatal(err)
	}

	location := func() string {
		t.Helper()
		loc, err := chromedp.Run(ctx, chromedp.Location())
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimPrefix(loc, a.URL)
	}
	do := func(steps ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, steps...); err != nil {
			t.Fatal(err)
		}
	}
	tabsShown := func() {
		t.Helper()
		do(chromedp.WaitVisible(chromedp.CSS("nav.tabs")))
		text, err := chromedp.Run(ctx, chromedp.Text(chromedp.CSS("nav.tabs")))
		if err != nil {
			t.Fatal(err)
		}
		for _, tab := range tabs {
			if !strings.Contains(text, tab) {
				t.Errorf("the tabs read %q, which lacks %q", text, tab)
			}
		}
	}

	// The first request goes to the setup screen.
	do(chromedp.Navigate(a.URL+"/"), chromedp.WaitVisible(chromedp.CSS(`input[name="confirm"]`)))
	if got := location(); got != "/setup" {
		t.Fatalf("the first request landed on %s, want /setup", got)
	}
	do(
		chromedp.SendKeys(chromedp.CSS(`input[name="password"]`), password),
		chromedp.SendKeys(chromedp.CSS(`input[name="confirm"]`), password),
		chromedp.SendKeys(chromedp.CSS(`input[name="name"]`), "Main Street Garage"),
		chromedp.Click(chromedp.CSS(`button[type="submit"]`)),
	)
	tabsShown()
	if got := location(); got != "/vehicles" {
		t.Errorf("setup landed on %s, want /vehicles", got)
	}

	// The page's colors follow the computer's light or dark setting.
	background := func(scheme string) string {
		t.Helper()
		do(chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
			_, err := cdp.Call(ctx, tg, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
				Features: []*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: scheme}},
			})
			return err
		}))
		bg, err := chromedp.Run(ctx, chromedp.Evaluate[string]("getComputedStyle(document.body).backgroundColor"))
		if err != nil {
			t.Fatal(err)
		}
		return bg
	}
	if light, dark := background("light"), background("dark"); light != "rgb(255, 255, 255)" || dark != "rgb(26, 26, 25)" {
		t.Errorf("the page background is %s when light and %s when dark, want rgb(255, 255, 255) and rgb(26, 26, 25)", light, dark)
	}

	// Sign out, then sign in again.
	do(
		chromedp.Click(chromedp.CSS(`form[action="/signout"] button`)),
		chromedp.WaitVisible(chromedp.CSS(`form[action="/signin"]`)),
	)
	if got := location(); got != "/signin" {
		t.Errorf("Sign out landed on %s, want /signin", got)
	}
	do(chromedp.Navigate(a.URL+"/money"), chromedp.WaitVisible(chromedp.CSS(`form[action="/signin"]`)))
	if got := location(); got != "/signin" {
		t.Errorf("after Sign out, /money landed on %s, want /signin", got)
	}
	do(
		chromedp.SendKeys(chromedp.CSS(`input[name="password"]`), password),
		chromedp.Click(chromedp.CSS(`button[type="submit"]`)),
	)
	tabsShown()

	// Add two vehicles from the "+ New vehicle" button.
	addVehicleInChrome := func(fields map[string]string, heading, subtitle string) {
		t.Helper()
		do(
			chromedp.Click(chromedp.CSS(`a[href="/vehicles/new"]`)),
			chromedp.WaitVisible(chromedp.CSS(`input[name="make"]`)),
		)
		for _, name := range []string{"year", "make", "model", "customer", "plate"} {
			if fields[name] != "" {
				do(chromedp.SendKeys(chromedp.CSS(`input[name="`+name+`"]`), fields[name]))
			}
		}
		do(
			chromedp.Click(chromedp.CSS(`form.vform button[type="submit"]`)),
			chromedp.WaitVisible(chromedp.CSS(`.phead h2`)),
		)
		got, err := chromedp.Run(ctx, chromedp.Text(chromedp.CSS(`.phead`)))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(got, heading) || !strings.Contains(got, subtitle) {
			t.Errorf("the new vehicle's heading reads %q, want %q and %q", got, heading, subtitle)
		}
	}
	addVehicleInChrome(map[string]string{"year": "2014", "make": "Honda", "model": "Accord", "customer": "Marcus Bell", "plate": "KLM-4821"}, "2014 Honda Accord", "Marcus Bell · KLM-4821")
	addVehicleInChrome(map[string]string{"make": "Ford", "model": "F-150", "customer": "Dee Rowan"}, "Ford F-150", "Dee Rowan")

	// The search box finds a vehicle by its name, its customer or its plate.
	placeholder, err := chromedp.Run(ctx, chromedp.AttributeValue(chromedp.CSS(`input[type="search"]`), "placeholder"))
	if err != nil {
		t.Fatal(err)
	}
	if placeholder.Value != "Find a vehicle or customer" {
		t.Errorf("the search box says %q, want \"Find a vehicle or customer\"", placeholder.Value)
	}
	shown := func() string {
		t.Helper()
		rows, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`[...document.querySelectorAll(".slist a")].filter(a => a.checkVisibility()).map(a => a.textContent.trim())`))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(rows, ", ")
	}
	nothingMatches := func() bool {
		t.Helper()
		v, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`document.getElementById("find-none").checkVisibility()`))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	typed := ""
	for _, tc := range []struct{ query, want string }{
		{"", "Ford F-150, 2014 Honda Accord"},
		{"dee", "Ford F-150"},
		{"klm-48", "2014 Honda Accord"},
		{"ACCORD", "2014 Honda Accord"},
		{"zzz", ""},
	} {
		do(chromedp.SendKeys(chromedp.CSS(`input[type="search"]`), strings.Repeat(kb.Backspace, len(typed))+tc.query))
		typed = tc.query
		if got := shown(); got != tc.want {
			t.Errorf("searching %q shows %q, want %q", tc.query, got, tc.want)
		}
		if got, want := nothingMatches(), tc.want == ""; got != want {
			t.Errorf("searching %q: \"Nothing matches.\" shown is %v, want %v", tc.query, got, want)
		}
	}

	logJobsInChrome(t, ctx, a.URL+"/vehicles/1")

	mu.Lock()
	defer mu.Unlock()
	if len(requests) == 0 {
		t.Fatal("recorded no requests, so the check below proves nothing")
	}
	for _, u := range requests {
		// Chrome draws the date field's calendar icon from a data: address
		// of its own, which carries the picture and fetches nothing.
		if !strings.HasPrefix(u, a.URL+"/") && !strings.HasPrefix(u, "data:") {
			t.Errorf("a page requested %s, which is not on the app", u)
		}
	}
}

// logJobsInChrome logs three jobs on the vehicle at vehicleURL, which has
// none: two that each add a new service, and one where the amounts fill in
// from those services and he types over one of them.
func logJobsInChrome(t *testing.T, ctx context.Context, vehicleURL string) {
	t.Helper()
	do := func(steps ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, steps...); err != nil {
			t.Fatal(err)
		}
	}
	value := func(name string) string {
		t.Helper()
		v, err := chromedp.Run(ctx, chromedp.Value(chromedp.CSS(`#job-form [name="`+name+`"]`)))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// form reads the picked services and the two amounts.
	form := func() string {
		t.Helper()
		chips, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`[...document.querySelectorAll("#picked .chip input")].map(i => i.value)`))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(chips, ", ") + " | " + value("spent") + " | " + value("charged")
	}
	check := func(step, want string) {
		t.Helper()
		if got := form(); got != want {
			t.Errorf("%s: the form reads %q, want %q", step, got, want)
		}
	}
	// saved waits for the page that a save leads to and returns its message
	// and its highlighted row.
	saved := func(save chromedp.Action[chromedp.Void]) (string, string) {
		t.Helper()
		do(chromedp.Evaluate[chromedp.Void](`document.body.dataset.before = "save"`), save,
			chromedp.WaitVisible(chromedp.CSS(`body:not([data-before]) .ok`)))
		message, err := chromedp.Run(ctx, chromedp.Text(chromedp.CSS(`.ok`)))
		if err != nil {
			t.Fatal(err)
		}
		row, err := chromedp.Run(ctx, chromedp.Text(chromedp.CSS(`tr.new`)))
		if err != nil {
			t.Fatal(err)
		}
		return message, strings.Join(strings.Fields(row), " ")
	}
	service := chromedp.CSS(`#service`)
	// addService types into the service box and presses Enter. The page
	// cancels that Enter, and a real keyboard then sends no character.
	// SendKeys with "\r" would send one anyway, which submits the form, so
	// this sends only the key down and up, as chromedp's docs show.
	addService := func(typed string) {
		t.Helper()
		do(chromedp.SendKeys(service, typed), chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
			for _, typ := range []input.DispatchKeyEventType{input.DispatchKeyEventTypeRawKeyDown, input.DispatchKeyEventTypeKeyUp} {
				if _, err := cdp.Call(ctx, tg, input.DispatchKeyEvent, input.DispatchKeyEventParams{
					Type: typ, Key: "Enter", Code: "Enter", WindowsVirtualKeyCode: 13, NativeVirtualKeyCode: 13,
				}); err != nil {
					return err
				}
			}
			return nil
		}))
	}

	do(chromedp.Navigate(vehicleURL), chromedp.WaitVisible(service))
	if got := value("date"); got != apptest.Start.Format("2006-01-02") {
		t.Errorf("the date starts as %s, want the app's today", got)
	}
	do(chromedp.SetValue(chromedp.CSS(`[name="date"]`), "2026-11-18"))

	// The first job, with a service the price list does not have yet. Enter
	// in an amount saves it.
	addService("wiper blades")
	check("a new service", "Wiper blades |  | ")
	do(chromedp.SendKeys(chromedp.CSS(`[name="spent"]`), "18.40"))
	message, row := saved(chromedp.SendKeys(chromedp.CSS(`[name="charged"]`), "35\r"))
	if message != "Saved job 1001: Wiper blades." || row != "Nov 18, 2026 Wiper blades $18.40 $35.00 +$16.60" {
		t.Errorf("after the first save the message is %q and the highlighted row %q", message, row)
	}
	if got := value("date"); got != "2026-11-18" {
		t.Errorf("after a save the date is %s, want 2026-11-18 as he set it", got)
	}

	// The second job puts a second service on the price list.
	addService("oil change")
	do(chromedp.SendKeys(chromedp.CSS(`[name="spent"]`), "12.50"))
	message, _ = saved(chromedp.SendKeys(chromedp.CSS(`[name="charged"]`), "45\r"))
	if message != "Saved job 1002: Oil change." {
		t.Errorf("after the second save the message is %q", message)
	}

	// The third job: part of a name finds the service and fills in its
	// amounts, and a second service adds to them. A new service adds
	// nothing, and Backspace removes it.
	addService("wip")
	check("picking a service", "Wiper blades | 18.40 | 35.00")
	addService("oil")
	check("picking a second service", "Wiper blades, Oil change | 30.90 | 80.00")
	suggested, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`[...document.querySelectorAll("#services option:not(:disabled)")].map(o => o.value)`))
	if err != nil {
		t.Fatal(err)
	}
	if len(suggested) != 0 {
		t.Errorf("the box still suggests %q, which are picked", suggested)
	}
	addService("tire rotation")
	check("adding a new service", "Wiper blades, Oil change, Tire rotation | 30.90 | 80.00")
	do(chromedp.SendKeys(service, kb.Backspace))
	check("Backspace", "Wiper blades, Oil change | 30.90 | 80.00")

	// He types over what he charged. Removing and adding a service changes
	// spent and leaves charged as he typed it.
	do(chromedp.SendKeys(chromedp.CSS(`[name="charged"]`), strings.Repeat(kb.Backspace, 5)+"100"))
	do(chromedp.Click(chromedp.CSS(`#picked .chip button`)))
	check("removing a service with its ×", "Oil change | 12.50 | 100")
	addService("WIPER")
	check("adding it again", "Oil change, Wiper blades | 30.90 | 100")

	// Enter in the empty service box saves.
	message, row = saved(chromedp.SendKeys(service, "\r"))
	if message != "Saved job 1003: Oil change, Wiper blades." || row != "Nov 18, 2026 Oil change, Wiper blades $30.90 $100.00 +$69.10" {
		t.Errorf("after the third save the message is %q and the highlighted row %q", message, row)
	}
}
