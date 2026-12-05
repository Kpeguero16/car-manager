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
// mechanic would: set up, sign out and in again, add vehicles, find one, log
// jobs on it, log more on "All jobs" and filter them there, then edit a job.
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
		rows, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`[...document.querySelectorAll(".slist .cust a")].filter(a => a.checkVisibility()).map(a => a.textContent.trim())`))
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
	allJobsInChrome(t, ctx, a.URL)
	editJobInChrome(t, ctx, a.URL)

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

// pressEnter presses Enter in the focused field. The service box cancels
// that Enter, and a real keyboard then sends no character. SendKeys with
// "\r" would send one anyway, which submits the form, so this sends only the
// key down and up, as chromedp's docs show.
func pressEnter() chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
		for _, typ := range []input.DispatchKeyEventType{input.DispatchKeyEventTypeRawKeyDown, input.DispatchKeyEventTypeKeyUp} {
			if _, err := cdp.Call(ctx, tg, input.DispatchKeyEvent, input.DispatchKeyEventParams{
				Type: typ, Key: "Enter", Code: "Enter", WindowsVirtualKeyCode: 13, NativeVirtualKeyCode: 13,
			}); err != nil {
				return err
			}
		}
		return nil
	})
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
		row, err := chromedp.Run(ctx, chromedp.Evaluate[string](`[...document.querySelectorAll("tr.new td:not(.acts)")].map((c) => c.innerText).join(" ")`))
		if err != nil {
			t.Fatal(err)
		}
		return message, strings.Join(strings.Fields(row), " ")
	}
	service := chromedp.CSS(`#service`)
	addService := func(typed string) {
		t.Helper()
		do(chromedp.SendKeys(service, typed), pressEnter())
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

// allJobsInChrome works on "All jobs" after logJobsInChrome has logged three
// jobs on the Accord on November 18. Partway through a job it adds a vehicle
// from the picker, comes back to the job and saves it on that vehicle. It
// logs a job in October on the F-150, and filters the list.
func allJobsInChrome(t *testing.T, ctx context.Context, appURL string) {
	t.Helper()
	do := func(steps ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, steps...); err != nil {
			t.Fatal(err)
		}
	}
	read := func(script string) string {
		t.Helper()
		v, err := chromedp.Run(ctx, chromedp.Evaluate[string](script))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// pick picks the vehicle named name in the picker, as a click on it
	// would.
	pick := func(name string) {
		t.Helper()
		do(chromedp.Evaluate[chromedp.Void](`{
			const s = document.getElementById("vehicle");
			s.value = [...s.options].find((o) => o.text === ` + "`" + name + "`" + `).value;
			s.dispatchEvent(new Event("change", { bubbles: true }));
		}`))
	}
	picked := func() string { return read(`document.getElementById("vehicle").selectedOptions[0].text`) }
	date := func() string { return read(`document.querySelector('#job-form [name="date"]').value`) }

	do(chromedp.Navigate(appURL+"/vehicles"), chromedp.WaitVisible(chromedp.CSS(`#vehicle`)))
	// He saved the Accord's jobs with November 18, which follows him here.
	if got := date(); got != "2026-11-18" {
		t.Errorf("All jobs starts on %s, want 2026-11-18 as he last saved", got)
	}

	// form reads the date, the picked services and the two amounts.
	form := func() string {
		return read(`[document.querySelector('#job-form [name="date"]').value,
			[...document.querySelectorAll("#picked .chip input")].map((i) => i.value).join(", "),
			document.querySelector('#job-form [name="spent"]').value,
			document.querySelector('#job-form [name="charged"]').value].join(" | ")`)
	}

	// He starts a job, then finds its vehicle isn't on the list.
	// "+ New vehicle…" opens the vehicle form, and saving comes back to the
	// job he was typing, with the new vehicle picked and the cursor in the
	// services box.
	do(chromedp.SetValue(chromedp.CSS(`#job-form [name="date"]`), "2026-11-19"),
		chromedp.SendKeys(chromedp.CSS(`#service`), "battery"), pressEnter(),
		chromedp.SendKeys(chromedp.CSS(`#job-form [name="spent"]`), "150"),
		chromedp.SendKeys(chromedp.CSS(`#job-form [name="charged"]`), "180"))
	pick("+ New vehicle…")
	do(chromedp.WaitVisible(chromedp.CSS(`input[name="make"]`)))
	for name, typed := range map[string]string{"year": "2008", "make": "Toyota", "model": "Tacoma", "customer": "Marcus Bell"} {
		do(chromedp.SendKeys(chromedp.CSS(`input[name="`+name+`"]`), typed))
	}
	do(chromedp.Click(chromedp.CSS(`form.vform button[type="submit"]`)), chromedp.WaitVisible(chromedp.CSS(`#vehicle`)))
	if got := picked(); got != "2008 Toyota Tacoma" {
		t.Errorf("back on All jobs the picker shows %q, want the new 2008 Toyota Tacoma", got)
	}
	if got := read(`document.activeElement.id`); got != "service" {
		t.Errorf("back on All jobs the cursor is in %q, want the services box", got)
	}
	if got := form(); got != "2026-11-19 | Battery | 150 | 180" {
		t.Fatalf("back on All jobs the form reads %q, want the job he was typing", got)
	}
	do(chromedp.Evaluate[chromedp.Void](`document.body.dataset.before = "save"`),
		chromedp.Click(chromedp.CSS(`#job-form button[type="submit"]`)),
		chromedp.WaitVisible(chromedp.CSS(`body:not([data-before]) .ok`)))
	if got := read(`document.querySelector(".ok").textContent`); got != "Saved job 1004 on the 2008 Toyota Tacoma: Battery." {
		t.Errorf("after saving on All jobs the message is %q", got)
	}
	if got := picked(); got != "Choose…" {
		t.Errorf("after a save the picker shows %q, want Choose…", got)
	}
	if got := read(`document.activeElement.id`); got != "vehicle" {
		t.Errorf("after a save the cursor is in %q, want the picker", got)
	}

	// With no vehicle picked the app says why it refused the job, and the
	// form keeps what he typed.
	do(chromedp.SendKeys(chromedp.CSS(`#service`), "inspection"), pressEnter(),
		chromedp.Evaluate[chromedp.Void](`document.body.dataset.before = "save"`),
		chromedp.Click(chromedp.CSS(`#job-form button[type="submit"]`)),
		chromedp.WaitVisible(chromedp.CSS(`body:not([data-before]) .msg`)))
	if got := read(`document.querySelector(".msg").textContent`); got != "Pick the vehicle the job was on." {
		t.Errorf("a job with no vehicle shows %q", got)
	}
	do(chromedp.SetValue(chromedp.CSS(`#job-form [name="date"]`), "2026-10-02"))
	pick("Ford F-150")
	do(chromedp.Evaluate[chromedp.Void](`document.body.dataset.before = "save"`),
		chromedp.SendKeys(chromedp.CSS(`#job-form [name="charged"]`), "60"),
		chromedp.SendKeys(chromedp.CSS(`#job-form [name="note"]`), "Brakes squeal\r"),
		chromedp.WaitVisible(chromedp.CSS(`body:not([data-before]) .ok`)))
	if got := date(); got != "2026-10-02" {
		t.Errorf("after a save on All jobs the date is %s, want 2026-10-02 as he set it", got)
	}

	// The filter matches the vehicle, the customer, a service or the note,
	// and the month rows and totals follow what is shown.
	shown := func() string {
		t.Helper()
		rows, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`[...document.querySelectorAll("#all-jobs tbody tr, #all-totals, #filter-none")]
			.filter((r) => r.checkVisibility())
			.map((r) => r.cells
				? [...r.cells].filter((c) => !c.classList.contains("acts")).map((c) => c.innerText.trim().replace(/\s+/g, " ")).join(" | ")
				: [...(r.children.length ? r.children : [r])].map((c) => c.innerText.trim().replace(/\s+/g, " ")).join(" "))`))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(rows, "\n")
	}
	everyJob := []string{
		"November 2026 · 4 jobs | $211.80 | $360.00 | +$148.20",
		"Nov 19 | 2008 Toyota Tacoma · Marcus Bell | Battery | $150.00 | $180.00 | +$30.00",
		"Nov 18 | 2014 Honda Accord · Marcus Bell | Oil change, Wiper blades | $30.90 | $100.00 | +$69.10",
		"Nov 18 | 2014 Honda Accord · Marcus Bell | Oil change | $12.50 | $45.00 | +$32.50",
		"Nov 18 | 2014 Honda Accord · Marcus Bell | Wiper blades | $18.40 | $35.00 | +$16.60",
		"October 2026 · 1 job | $0.00 | $60.00 | +$60.00",
		"Oct 2 | Ford F-150 · Dee Rowan | Inspection Brakes squeal | $0.00 | $60.00 | +$60.00",
		"All jobs · 5 Spent $211.80 Charged $420.00 Profit +$208.20",
	}
	typed := ""
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"", everyJob},
		{"dee", []string{
			"October 2026 · 1 job | $0.00 | $60.00 | +$60.00",
			"Oct 2 | Ford F-150 · Dee Rowan | Inspection Brakes squeal | $0.00 | $60.00 | +$60.00",
			"Filtered · 1 Spent $0.00 Charged $60.00 Profit +$60.00",
		}},
		{"WIPER", []string{
			"November 2026 · 2 jobs | $49.30 | $135.00 | +$85.70",
			"Nov 18 | 2014 Honda Accord · Marcus Bell | Oil change, Wiper blades | $30.90 | $100.00 | +$69.10",
			"Nov 18 | 2014 Honda Accord · Marcus Bell | Wiper blades | $18.40 | $35.00 | +$16.60",
			"Filtered · 2 Spent $49.30 Charged $135.00 Profit +$85.70",
		}},
		{"squeal", []string{
			"October 2026 · 1 job | $0.00 | $60.00 | +$60.00",
			"Oct 2 | Ford F-150 · Dee Rowan | Inspection Brakes squeal | $0.00 | $60.00 | +$60.00",
			"Filtered · 1 Spent $0.00 Charged $60.00 Profit +$60.00",
		}},
		{"tacoma", []string{
			"November 2026 · 1 job | $150.00 | $180.00 | +$30.00",
			"Nov 19 | 2008 Toyota Tacoma · Marcus Bell | Battery | $150.00 | $180.00 | +$30.00",
			"Filtered · 1 Spent $150.00 Charged $180.00 Profit +$30.00",
		}},
		{"zzz", []string{"Nothing matches."}},
		// Clearing the filter shows every job again.
		{"", everyJob},
	} {
		do(chromedp.SendKeys(chromedp.CSS(`#filter`), strings.Repeat(kb.Backspace, len(typed))+tc.query))
		typed = tc.query
		want := strings.Join(tc.want, "\n")
		if got := shown(); got != want {
			t.Errorf("filtering %q shows\n%s\nwant\n%s", tc.query, got, want)
		}
	}
}

// editJobInChrome runs after allJobsInChrome. It removes Inspection from the
// price list and checks that typing it on a job still fills in its amounts.
// Then it edits the Accord's oil change: adding a service leaves the saved
// amounts alone, and the saved job keeps its number.
func editJobInChrome(t *testing.T, ctx context.Context, appURL string) {
	t.Helper()
	do := func(steps ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, steps...); err != nil {
			t.Fatal(err)
		}
	}
	read := func(script string) string {
		t.Helper()
		v, err := chromedp.Run(ctx, chromedp.Evaluate[string](script))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// form reads the picked services and the two amounts.
	form := func() string {
		return read(`[[...document.querySelectorAll("#picked .chip input")].map((i) => i.value).join(", "),
			document.querySelector('#job-form [name="spent"]').value,
			document.querySelector('#job-form [name="charged"]').value].join(" | ")`)
	}
	// reload runs the steps and waits for the page they lead to.
	reload := func(wait string, steps ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		do(chromedp.Evaluate[chromedp.Void](`document.body.dataset.before = "load"`))
		do(steps...)
		do(chromedp.WaitVisible(chromedp.CSS(`body:not([data-before]) ` + wait)))
	}
	service := chromedp.CSS(`#service`)

	// Jobs use Inspection, so Remove hides it.
	do(chromedp.Navigate(appURL+"/prices"), chromedp.WaitVisible(chromedp.CSS(`table.prices`)))
	reload("table.prices", chromedp.Evaluate[chromedp.Void](`[...document.querySelectorAll("table.prices tr")]
		.find((tr) => tr.querySelector('input[name="name"]')?.value === "Inspection")
		.querySelector('button[form^="remove-"]').click()`))

	do(chromedp.Navigate(appURL+"/vehicles/1"), chromedp.WaitVisible(service))
	if got := read(`[...document.querySelectorAll("#services option")].map((o) => o.value).join(", ")`); strings.Contains(got, "Inspection") {
		t.Errorf("the job form suggests %q, which holds the removed Inspection", got)
	}
	do(chromedp.SendKeys(service, "inspection"), pressEnter())
	if got := form(); got != "Inspection |  | 60.00" {
		t.Errorf("typing the removed Inspection leaves the form reading %q, want its amounts", got)
	}

	// Edit opens the oil change with its saved amounts.
	reload(".ehead", chromedp.Click(chromedp.CSS(`a[href="/vehicles/1/jobs/1002/edit"]`)))
	if got := read(`document.querySelector(".ehead").textContent`); got != "Edit job 1002" {
		t.Errorf("the form's heading reads %q", got)
	}
	if got := form(); got != "Oil change | 12.50 | 45.00" {
		t.Errorf("the edit form reads %q", got)
	}
	do(chromedp.SendKeys(service, "wiper"), pressEnter())
	if got := form(); got != "Oil change, Wiper blades | 12.50 | 45.00" {
		t.Errorf("adding a service to the saved job leaves the form reading %q, want the saved amounts", got)
	}
	do(chromedp.SetValue(chromedp.CSS(`#job-form [name="charged"]`), "60"))
	reload(".ok", chromedp.Click(chromedp.CSS(`#job-form button[type="submit"]`)))
	if got := read(`document.querySelector(".ok").textContent`); got != "Saved job 1002: Oil change, Wiper blades." {
		t.Errorf("after saving the edit the message is %q", got)
	}
	row := read(`[...document.querySelectorAll("tr.new td:not(.acts)")].map((c) => c.innerText).join(" ")`)
	if got := strings.Join(strings.Fields(row), " "); got != "Nov 18, 2026 Oil change, Wiper blades $12.50 $60.00 +$47.50" {
		t.Errorf("the edited job reads %q", got)
	}
	if got := strings.Join(strings.Fields(read(`document.querySelector(".totals").innerText`)), " "); got != "Charged $195.00 · Spent $61.80 · Profit +$133.20" {
		t.Errorf("after the edit the vehicle's totals read %q", got)
	}
}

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
