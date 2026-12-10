package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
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
		// of its own, which carries the picture and fetches nothing. A
		// blob: address on the app is a photo he picked, shown small from
		// the browser's memory before it is sent.
		if !strings.HasPrefix(u, a.URL+"/") && !strings.HasPrefix(u, "data:") && !strings.HasPrefix(u, "blob:"+a.URL+"/") {
			t.Errorf("a page requested %s, which is not on the app", u)
		}
	}
}

// pressEnter presses Enter in the focused field. The service box cancels
// that Enter, and a real keyboard then sends no character. SendKeys with
// "\r" would send one anyway, which submits the form, so this sends only the
// key down and up, as chromedp's docs show.
func pressEnter() chromedp.Action[chromedp.Void] {
	return pressKey("Enter", "Enter", 13)
}

// pressKey presses one key in the focused element, down and up, with no
// character: key and code name it, and keyCode is its key code.
func pressKey(key, code string, keyCode int64) chromedp.Action[chromedp.Void] {
	return chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
		for _, typ := range []input.DispatchKeyEventType{input.DispatchKeyEventTypeRawKeyDown, input.DispatchKeyEventTypeKeyUp} {
			if _, err := cdp.Call(ctx, tg, input.DispatchKeyEvent, input.DispatchKeyEventParams{
				Type: typ, Key: key, Code: code, WindowsVirtualKeyCode: keyCode, NativeVirtualKeyCode: keyCode,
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
		row, err := chromedp.Run(ctx, chromedp.Evaluate[string](`[...document.querySelectorAll("tr.new td:not(.acts):not(.rcs)")].map((c) => c.innerText).join(" ")`))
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

	// He attaches a photo of the parts receipt, and by mistake a text file.
	// The browser leaves the text file out and says so, and the photo waits
	// by name until he saves.
	photo, err := filepath.Abs(filepath.Join("testdata", "parts-receipts", "receipt.png"))
	if err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(notes, []byte("not a photo"), 0o600); err != nil {
		t.Fatal(err)
	}
	do(chromedp.SetUploadFiles(chromedp.CSS(`#job-form input[name="parts_receipt"]`), []string{photo, notes}),
		chromedp.WaitVisible(chromedp.CSS(`#job-form [data-left]:not([hidden])`)))
	waiting, err := chromedp.Run(ctx, chromedp.Evaluate[string](`[...document.querySelectorAll("#job-form .fchip .fname")].map((s) => s.textContent).join(", ")
		+ " | " + document.querySelector("#job-form [data-left]").textContent`))
	if err != nil {
		t.Fatal(err)
	}
	if waiting != "receipt.png | Left out notes.txt: it isn't a JPEG, PNG, HEIC or PDF file." {
		t.Errorf("after picking two files the form reads %q", waiting)
	}

	// He drags a second photo onto the page, and it joins the first. A
	// test can't drag from the desktop, so the page gets the drop event a
	// browser sends, holding a small PNG.
	do(chromedp.Evaluate[chromedp.Void](`(() => {
		const png = Uint8Array.from(atob("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="), (c) => c.charCodeAt(0));
		const files = new DataTransfer();
		files.items.add(new File([png], "dropped.png", { type: "image/png" }));
		document.querySelector("main").dispatchEvent(new DragEvent("drop", { dataTransfer: files, bubbles: true, cancelable: true }));
	})()`), chromedp.WaitVisible(chromedp.CSS(`#job-form .fchip:nth-child(2)`)))
	waiting, err = chromedp.Run(ctx, chromedp.Evaluate[string](`[...document.querySelectorAll("#job-form .fchip .fname")].map((s) => s.textContent).join(", ")
		+ " | " + document.querySelector('#job-form input[name="parts_receipt"]').files.length`))
	if err != nil {
		t.Fatal(err)
	}
	if waiting != "receipt.png, dropped.png | 2" {
		t.Errorf("after dropping a photo the form reads %q, want both photos waiting", waiting)
	}
	if n, err := chromedp.Run(ctx, chromedp.Evaluate[int](`document.querySelectorAll("#job-form .fchip img").length`)); err != nil || n != 2 {
		t.Errorf("the form shows %d of the two photos small (%v)", n, err)
	}

	// Enter in the empty service box saves, with the photos.
	message, row = saved(chromedp.SendKeys(service, "\r"))
	if message != "Saved job 1003: Oil change, Wiper blades." || row != "Nov 18, 2026 Oil change, Wiper blades $30.90 $100.00 +$69.10" {
		t.Errorf("after the third save the message is %q and the highlighted row %q", message, row)
	}
	receipts, err := chromedp.Run(ctx, chromedp.Text(chromedp.CSS(`tr.new td.rcs`)))
	if err != nil {
		t.Fatal(err)
	}
	// Without vipsthumbnail, outside CI, the app skips the photos, and the
	// rest of the flow goes on.
	if haveVips(t) && receipts != "2 parts receipts" {
		t.Errorf("after saving with two photos the job's parts receipts read %q", receipts)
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
		return evalString(t, ctx, script)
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
				? [...r.cells].filter((c) => !c.classList.contains("acts") && !c.classList.contains("rcs")).map((c) => c.innerText.trim().replace(/\s+/g, " ")).join(" | ")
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
		return evalString(t, ctx, script)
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
	row := read(`[...document.querySelectorAll("tr.new td:not(.acts):not(.rcs)")].map((c) => c.innerText).join(" ")`)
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
	a, b := setUp(t)
	addVehicle(t, b, accord)
	archive(t, b, addVehicle(t, b, f150).Path)
	ctx := signedInChrome(t, a.URL)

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

	do(chromedp.WaitVisible(chromedp.CSS(`#show-archived`)))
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

// TestEachPrintoutPrintsOnlyItsSheetInBlackOnWhite opens each printout in
// headless Chrome the way the mechanic does, with the computer set to dark:
// "Export" on a vehicle's page, the "Vehicle" picker and "My records" on the
// Export tab, and "Customer receipt" on a job row. The sheet follows the
// picker. "Print / Save PDF" opens the print dialog, printing shows only the
// sheet, in black on white, and Chrome saves it as a PDF that holds the
// whole sheet and nothing else.
func TestEachPrintoutPrintsOnlyItsSheetInBlackOnWhite(t *testing.T) {
	a, b := setUp(t)
	accordPage := addVehicle(t, b, accord).Path
	// More jobs than fit on one sheet of paper, so a printout cut off at
	// the bottom of the screen or of its first page would show.
	for i := range 45 {
		date := time.Date(2026, time.January, 1+5*i, 0, 0, 0, 0, time.UTC).Format("2006-01-02")
		logJob(t, b, accordPage, job{date: date, services: []string{"Oil change"}, odometer: strconv.Itoa(80000 + 500*i), spent: "12.34", charged: "45"})
	}
	tacomaPage := addVehicle(t, b, tacoma).Path

	ctx := signedInChrome(t, a.URL)

	do := func(t *testing.T, steps ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, steps...); err != nil {
			t.Fatal(err)
		}
	}
	// next does step, which leads to another page, and waits for that
	// page's printout. It returns the printout's title and the name under
	// it.
	next := func(t *testing.T, step string, action chromedp.Action[chromedp.Void]) string {
		t.Helper()
		do(t, chromedp.Evaluate[chromedp.Void](`document.body.dataset.before = ""`), action)
		wait, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := chromedp.Do(wait, chromedp.WaitVisible(chromedp.CSS(`body:not([data-before]) .sheet`))); err != nil {
			t.Fatalf("%s opened no printout: %v", step, err)
		}
		return evalString(t, ctx, `document.querySelector(".sheet-t").textContent + " " + document.querySelector(".sheet-s").textContent`)
	}
	opens := func(t *testing.T, step string, action chromedp.Action[chromedp.Void], want string) {
		t.Helper()
		if got := next(t, step, action); got != want {
			t.Errorf("%s opened %q, want %q", step, got, want)
		}
	}
	vehiclePage := func(t *testing.T, path string) {
		t.Helper()
		do(t, chromedp.Navigate(a.URL+path), chromedp.WaitVisible(chromedp.CSS(`.phead`)))
	}
	export := chromedp.Click(chromedp.Search(`//a[@class="btn" and .="Export"]`))
	// pick picks the vehicle named name in the "Vehicle" picker, as
	// choosing it from the list does.
	pick := func(name string) chromedp.Action[chromedp.Void] {
		return chromedp.Evaluate[chromedp.Void](`{
			const picker = document.querySelector('select[name="vehicle"]');
			picker.value = [...picker.options].find((o) => o.text === ` + strconv.Quote(name) + `).value;
			picker.dispatchEvent(new Event("change", {bubbles: true}));
		}`)
	}

	everyJob := "45 jobs, Jan 2026 to Aug 2026."
	for _, printout := range []struct {
		name string
		// open goes from a vehicle's page to the printout, as the mechanic
		// does.
		open func(t *testing.T)
		// pdf is text the PDF holds, and secret is text it must not.
		pdf, secret []string
	}{
		// The sheet's titles print in capitals.
		{"service history", func(t *testing.T) {
			vehiclePage(t, tacomaPage)
			opens(t, `"Export" on the Tacoma's page`, export, "Service history 2008 Toyota Tacoma")
			opens(t, "picking the Accord", pick("2014 Honda Accord"), "Service history 2014 Honda Accord")
		},
			[]string{"SERVICE HISTORY", "2014 Honda Accord", "Serviced by Main Street Garage", "Jan 1, 2026 80,000 Oil change", "Aug 9, 2026 102,000 Oil change", everyJob},
			[]string{"$", "12.34"}},
		{"My records", func(t *testing.T) {
			vehiclePage(t, accordPage)
			opens(t, `"Export" on the Accord's page`, export, "Service history 2014 Honda Accord")
			opens(t, `"My records"`, chromedp.Click(chromedp.Search(`//button[.="My records"]`)), "My records, not for the customer 2014 Honda Accord")
			// My records stays on as he picks other vehicles.
			opens(t, "picking the Tacoma", pick("2008 Toyota Tacoma"), "My records, not for the customer 2008 Toyota Tacoma")
			opens(t, "picking the Accord", pick("2014 Honda Accord"), "My records, not for the customer 2014 Honda Accord")
		},
			[]string{"MY RECORDS, NOT FOR THE CUSTOMER", "Jan 1, 2026 80,000 Oil change $12.34 $45.00 +$32.66", "Aug 9, 2026 102,000 Oil change $12.34 $45.00 +$32.66", "Total $555.30 $2,025.00 +$1,469.70", everyJob},
			nil},
		{"customer receipt", func(t *testing.T) {
			vehiclePage(t, accordPage)
			opens(t, `"Customer receipt" on the Accord's first job`, chromedp.Click(chromedp.Search(`//tr[td[1]="Jan 1, 2026"]//a[.="Customer receipt"]`)), "Receipt Main Street Garage")
		},
			[]string{"RECEIPT", "Main Street Garage", "No. 1001", "Oil change", "Total paid $45.00", "Thank you."},
			[]string{"12.34"}},
	} {
		t.Run(printout.name, func(t *testing.T) {
			emulate := func(media string) {
				t.Helper()
				do(t, chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
					_, err := cdp.Call(ctx, tg, emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{
						Media:    media,
						Features: []*emulation.MediaFeature{{Name: "prefers-color-scheme", Value: "dark"}},
					})
					return err
				}))
			}

			emulate("screen")
			printout.open(t)

			// Headless Chrome shows no print dialog, so the test stands in
			// for the one window.print opens and counts the times it opens.
			do(t, chromedp.Evaluate[chromedp.Void](`window.printed = 0; window.print = () => window.printed++`),
				chromedp.Click(chromedp.CSS(`#print`)))
			if got := evalString(t, ctx, `String(window.printed)`); got != "1" {
				t.Errorf("pressing Print / Save PDF opened the print dialog %s times, want once", got)
			}

			// On the dark screen the text is light, so what follows tests
			// the print stylesheet.
			if got := evalString(t, ctx, `getComputedStyle(document.body).color`); got == "rgb(0, 0, 0)" {
				t.Fatalf("on the dark screen the text is already %s", got)
			}
			emulate("print")
			shown := evalString(t, ctx, `document.body.innerText.replace(/\s+/g, " ").trim()`)
			sheet := evalString(t, ctx, `document.querySelector(".sheet").innerText.replace(/\s+/g, " ").trim()`)
			if shown != sheet {
				t.Errorf("printing shows\n%s\nwant only the sheet\n%s", shown, sheet)
			}
			// Every element from the page down to the sheet, and every one
			// inside it, has black text and a white background or none.
			colors := evalString(t, ctx, `{
				const all = [...document.querySelectorAll(".sheet *")];
				for (let e = document.querySelector(".sheet"); e; e = e.parentElement) all.push(e);
				all.flatMap((e) => {
					const s = getComputedStyle(e), name = e.tagName.toLowerCase() + (e.className ? "." + e.className : "");
					return [
						s.color === "rgb(0, 0, 0)" ? "" : name + " has text " + s.color,
						["rgba(0, 0, 0, 0)", "rgb(255, 255, 255)"].includes(s.backgroundColor) ? "" : name + " has background " + s.backgroundColor,
					];
				}).filter(Boolean).join("\n");
			}`)
			if colors != "" {
				t.Errorf("printing is not black on white:\n%s", colors)
			}

			var pdf []byte
			do(t, chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
				res, err := cdp.Call(ctx, tg, page.PrintToPDF, page.PrintToPDFParams{})
				pdf = res.Data
				return err
			}))
			if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
				t.Fatalf("Chrome printed %d bytes that are not a PDF", len(pdf))
			}
			text := pdfText(t, pdf)
			for _, want := range printout.pdf {
				if !strings.Contains(text, want) {
					t.Errorf("the PDF lacks %q. It reads:\n%s", want, text)
				}
			}
			for _, unwanted := range append(printout.secret, "Print / Save PDF", "Sign out", "Vehicles & jobs", "Find a vehicle", "Back") {
				if strings.Contains(text, unwanted) {
					t.Errorf("the PDF shows %q. It reads:\n%s", unwanted, text)
				}
			}
		})
	}
}

func TestMyRecordsPrintsPartsReceiptsOnANewPageUnlessTurnedOff(t *testing.T) {
	needsPoppler(t)
	b, vehicle := vehicleWithJobs(t)
	j := job{date: "2026-11-18", spent: "41.37", services: []string{"Oil change"}}
	logJob(t, b, vehicle, j)
	pdfFile := sample(t, "parts-receipt-3-pages.pdf", "Parts store.dat")
	appURL := b.App().URL
	ctx := signedInChrome(t, appURL)

	do := func(steps ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, steps...); err != nil {
			t.Fatal(err)
		}
	}
	printSheet := func() []byte {
		t.Helper()
		var pdf []byte
		do(chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
			res, err := cdp.Call(ctx, tg, page.PrintToPDF, page.PrintToPDFParams{})
			pdf = res.Data
			return err
		}))
		return pdf
	}

	const toggle = `button[role="switch"][name="parts-receipts"]`
	do(chromedp.Navigate(appURL+vehicle+"/jobs/1001/parts-receipts"),
		chromedp.WaitVisible(chromedp.CSS(`#parts-receipts`)))
	do(chromedp.Evaluate[chromedp.Void](`(() => {
		const pdf = Uint8Array.from(atob(`+strconv.Quote(base64.StdEncoding.EncodeToString(pdfFile.Content))+`), (c) => c.charCodeAt(0));
		const files = new DataTransfer();
		files.items.add(new File([pdf], "Parts store.dat", { type: "application/octet-stream" }));
		document.querySelector("main").dispatchEvent(new DragEvent("drop", { dataTransfer: files, bubbles: true, cancelable: true }));
	})()`),
		chromedp.WaitVisible(chromedp.CSS(`#parts-receipts a[href="/parts-receipts/1"]`)),
		chromedp.Navigate(appURL+"/export?vehicle="+idOf(vehicle)+"&printout=my-records"),
		chromedp.WaitVisible(chromedp.CSS(toggle+`[aria-checked="true"]`)))
	pdf := printSheet()
	if first := pdfText(t, pdf, "-f", "1", "-l", "1"); !strings.Contains(first, "Oil change") || strings.Contains(first, "Parts receipts") {
		t.Errorf("the first printed page reads %q", first)
	}
	if second := pdfText(t, pdf, "-f", "2", "-l", "2"); !strings.Contains(second, "Parts receipts") || !strings.Contains(second, "Parts store.dat") {
		t.Errorf("the second printed page reads %q", second)
	}

	do(chromedp.Click(chromedp.CSS(toggle)), chromedp.WaitVisible(chromedp.CSS(toggle+`[aria-checked="false"]`)))
	if got := pdfText(t, printSheet()); strings.Contains(got, "Parts receipts") || !strings.Contains(got, "Oil change") {
		t.Errorf("My records with parts receipts turned off prints %q", got)
	}

	do(chromedp.Click(chromedp.CSS(toggle)), chromedp.WaitVisible(chromedp.CSS(toggle+`[aria-checked="true"]`)))
	if got := pdfText(t, printSheet()); !strings.Contains(got, "Parts store.dat") {
		t.Errorf("turning parts receipts back on prints %q", got)
	}
}

// signedInChrome is a Chrome tab signed in to the app at appURL.
func signedInChrome(t *testing.T, appURL string) context.Context {
	t.Helper()
	ctx := newChrome(t)
	if err := chromedp.Do(ctx, chromedp.Navigate(appURL+"/signin"),
		chromedp.SendKeys(chromedp.CSS(`input[name="password"]`), password),
		chromedp.Click(chromedp.CSS(`button[type="submit"]`)),
		chromedp.WaitVisible(chromedp.CSS(`nav.tabs`))); err != nil {
		t.Fatal(err)
	}
	return ctx
}

// evalString runs script on the page and returns the string it gives.
func evalString(t *testing.T, ctx context.Context, script string) string {
	t.Helper()
	got, err := chromedp.Run(ctx, chromedp.Evaluate[string](script))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// copySample copies a sample parts receipt to a file with the given name, for
// the browser to pick, and returns its path.
func copySample(t *testing.T, dir, file, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, sample(t, file, name).Content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInABrowserAPartsReceiptIsTakenByItsContentNotItsName(t *testing.T) {
	b, vehicle := vehicleWithJobs(t)
	logJob(t, b, vehicle, job{date: "2026-11-18", services: []string{"Oil change"}})
	appURL := b.App().URL
	ctx := signedInChrome(t, appURL)
	dir := t.TempDir()
	files := []string{
		copySample(t, dir, "receipt.png", "scan"),
		copySample(t, dir, "wide.jpg", "photo.txt"),
		copySample(t, dir, "iphone-portrait.heic", "phone.dat"),
		copySample(t, dir, "not-a-photo.jpg", "notes.jpg"),
	}
	if err := chromedp.Do(ctx, chromedp.Navigate(appURL+vehicle+"/jobs/1001/edit"),
		chromedp.WaitVisible(chromedp.CSS(`#job-form`)),
		chromedp.SetUploadFiles(chromedp.CSS(`#job-form input[name="parts_receipt"]`), files),
		chromedp.WaitVisible(chromedp.CSS(`#job-form [data-left]:not([hidden])`))); err != nil {
		t.Fatal(err)
	}
	// A list of types would grey out, in the dialog, a photo with another
	// name.
	if accept := evalString(t, ctx, `document.querySelector('#job-form input[name="parts_receipt"]').accept`); accept != "" {
		t.Errorf("the file dialog offers only %q, want every file", accept)
	}
	waiting := evalString(t, ctx, `[...document.querySelectorAll("#job-form .fchip .fname")].map((s) => s.textContent).join(", ")
		+ " | " + document.querySelector("#job-form [data-left]").textContent`)
	if want := "scan, photo.txt, phone.dat | Left out notes.jpg: it isn't a JPEG, PNG, HEIC or PDF file."; waiting != want {
		t.Fatalf("after picking four files the form reads %q, want %q", waiting, want)
	}
	// The PNG and the JPEG show small, though their names don't say what
	// they are. The browser can't show HEIC.
	if err := chromedp.Do(ctx, chromedp.WaitVisible(chromedp.CSS(`#job-form .fchip:nth-child(3) .badge`))); err != nil {
		t.Fatal(err)
	}
	small, err := chromedp.Run(ctx, chromedp.Evaluate[int](`Promise.all([...document.querySelectorAll("#job-form .fchip img")].map((i) => i.decode()))
		.then((all) => all.length)`, chromedp.EvalAwaitPromise))
	if err != nil || small != 2 {
		t.Errorf("the form shows %d photos small, want 2 (%v)", small, err)
	}

	if err := chromedp.Do(ctx, chromedp.Click(chromedp.CSS(`#job-form button[type="submit"]`)),
		chromedp.WaitVisible(chromedp.CSS(`tr.new`))); err != nil {
		t.Fatal(err)
	}
	receipts, err := chromedp.Run(ctx, chromedp.Text(chromedp.CSS(`tr.new td.rcs`)))
	if err != nil {
		t.Fatal(err)
	}
	if haveVips(t) && receipts != "3 parts receipts" {
		t.Errorf("after saving, the job's parts receipts read %q, want 3 parts receipts", receipts)
	}
}

func TestInABrowserTheReasonAPartsReceiptWasLeftOutStaysAfterTheOthersAreSent(t *testing.T) {
	needsVips(t)
	b, vehicle := vehicleWithJobs(t)
	logJob(t, b, vehicle, job{date: "2026-11-18", services: []string{"Oil change"}})
	appURL := b.App().URL
	ctx := signedInChrome(t, appURL)
	dir := t.TempDir()
	files := []string{
		copySample(t, dir, "receipt.png", "scan.png"),
		copySample(t, dir, "not-a-photo.jpg", "notes.txt"),
		copySample(t, dir, "over-25-mb.jpg", "huge.jpg"),
	}
	panel := appURL + vehicle + "/jobs/1001/parts-receipts"
	// The good photo is sent at once, which loads the page again.
	if err := chromedp.Do(ctx, chromedp.Navigate(panel),
		chromedp.WaitVisible(chromedp.CSS(`#parts-receipts`)),
		pickOnPanel(files...),
		chromedp.WaitVisible(chromedp.CSS(`#parts-receipts .rcard`))); err != nil {
		t.Fatal(err)
	}
	// The photo's card can show before the new page's script has run.
	if _, err := chromedp.Run(ctx, chromedp.Poll[bool](`document.readyState === "complete"`)); err != nil {
		t.Fatal(err)
	}
	want := "Left out notes.txt: it isn't a JPEG, PNG, HEIC or PDF file. Left out huge.jpg: it is over 25 MB."
	if got := evalString(t, ctx, panelMessages); got != want {
		t.Errorf("after sending the good photo the page says %q, want %q", got, want)
	}

	// The message is about that upload only.
	if err := chromedp.Do(ctx, chromedp.Navigate(panel),
		chromedp.WaitVisible(chromedp.CSS(`#parts-receipts .rcard`))); err != nil {
		t.Fatal(err)
	}
	if got := evalString(t, ctx, panelMessages); got != "" {
		t.Errorf("opening the parts receipts again still says %q", got)
	}
}

// pickOnPanel picks files with the button on a job's parts receipts.
func pickOnPanel(files ...string) chromedp.Action[chromedp.Void] {
	return chromedp.SetUploadFiles(chromedp.CSS(`#parts-receipts input[name="parts_receipt"]`), files)
}

// panelMessages reads the messages a job's parts receipts show.
const panelMessages = `[...document.querySelectorAll("#parts-receipts .msg:not([hidden])")].map((m) => m.textContent).join(" | ")`

// panelInChrome logs a job and opens its parts receipts in a signed-in tab.
// It returns the tab, the vehicle's page and the address of the parts
// receipts.
func panelInChrome(t *testing.T) (ctx context.Context, b *apptest.Browser, vehicle, panel string) {
	t.Helper()
	b, vehicle = vehicleWithJobs(t)
	logJob(t, b, vehicle, job{date: "2026-11-18", services: []string{"Oil change"}})
	panel = b.App().URL + vehicle + "/jobs/1001/parts-receipts"
	ctx = signedInChrome(t, b.App().URL)
	if err := chromedp.Do(ctx, chromedp.Navigate(panel),
		chromedp.WaitVisible(chromedp.CSS(`#parts-receipts`))); err != nil {
		t.Fatal(err)
	}
	return ctx, b, vehicle, panel
}

func TestInABrowserAPartsReceiptThatCannotBeReadSaysSo(t *testing.T) {
	ctx, _, _, _ := panelInChrome(t)
	photo := copySample(t, t.TempDir(), "receipt.png", "scan.png")
	if err := chromedp.Do(ctx,
		chromedp.Evaluate[chromedp.Void](`Blob.prototype.arrayBuffer = () => Promise.reject(new Error("gone"))`),
		pickOnPanel(photo),
		chromedp.WaitVisible(chromedp.CSS(`#parts-receipts [data-left]:not([hidden])`))); err != nil {
		t.Fatal(err)
	}
	if got, want := evalString(t, ctx, panelMessages), "Left out scan.png: the app couldn't read it."; got != want {
		t.Errorf("the page says %q, want %q", got, want)
	}
}

// "+ Add" on the open job's row picks files from the keyboard too: it takes
// the focus, and Enter or Space opens the file chooser, as on a button.
func TestInABrowserAddOnTheOpenJobsRowPicksFilesFromTheKeyboard(t *testing.T) {
	ctx, _, _, _ := panelInChrome(t)
	// The file field counts the clicks that would open the chooser, and
	// keeps the chooser shut.
	if err := chromedp.Do(ctx, chromedp.Evaluate[chromedp.Void](`
		const field = document.querySelector('#parts-receipts input[type="file"]');
		field.addEventListener("click", (e) => { e.preventDefault(); field.dataset.opened = Number(field.dataset.opened || 0) + 1; });`)); err != nil {
		t.Fatal(err)
	}
	for _, key := range []struct {
		name, code string
		keyCode    int64
	}{{"Enter", "Enter", 13}, {" ", "Space", 32}} {
		if err := chromedp.Do(ctx,
			chromedp.Evaluate[chromedp.Void](`document.querySelector("td.rcs .rc.none").focus()`),
			pressKey(key.name, key.code, key.keyCode)); err != nil {
			t.Fatal(err)
		}
	}
	if got := evalString(t, ctx, `document.activeElement.textContent + " | " + (document.querySelector('#parts-receipts input[type="file"]').dataset.opened || "0")`); got != "+ Add | 2" {
		t.Errorf("after Enter and Space on the open job's Add, the focus and chooser count read %q, want %q", got, "+ Add | 2")
	}
}

func TestInABrowserALeftOutMessageDoesNotComeBackLater(t *testing.T) {
	ctx, b, vehicle, panel := panelInChrome(t)
	dir := t.TempDir()
	files := []string{
		copySample(t, dir, "receipt.png", "scan.png"),
		copySample(t, dir, "not-a-photo.jpg", "notes.txt"),
	}
	// The vehicle is archived from another computer while the page is open,
	// so the upload ends on the archived notice.
	archive(t, b, vehicle)
	if err := chromedp.Do(ctx, pickOnPanel(files...),
		chromedp.WaitVisible(chromedp.Search(`//*[contains(text(), "bring it back to change the job")]`))); err != nil {
		t.Fatal(err)
	}
	b.Post(vehicle+"/bring-back", nil)
	if err := chromedp.Do(ctx, chromedp.Navigate(panel),
		chromedp.WaitVisible(chromedp.CSS(`#parts-receipts`))); err != nil {
		t.Fatal(err)
	}
	if got := evalString(t, ctx, panelMessages); got != "" {
		t.Errorf("with nothing just sent the page says %q", got)
	}
}

func TestInABrowserASecondPickKeepsTheReasonFromTheFirst(t *testing.T) {
	needsVips(t)
	ctx, _, _, _ := panelInChrome(t)
	dir := t.TempDir()
	do := func(steps ...chromedp.Action[chromedp.Void]) {
		t.Helper()
		if err := chromedp.Do(ctx, steps...); err != nil {
			t.Fatal(err)
		}
	}
	waitFor := func(script string) {
		t.Helper()
		if _, err := chromedp.Run(ctx, chromedp.Poll[bool](script)); err != nil {
			t.Fatalf("waiting for %s: %v", script, err)
		}
	}
	// Hold the upload back, as a slow one would, and count the tries.
	do(chromedp.Evaluate[chromedp.Void](`window.sent = 0; document.querySelector("#parts-receipts").submit = () => window.sent++`))
	do(pickOnPanel(
		copySample(t, dir, "receipt.png", "first.png"),
		copySample(t, dir, "not-a-photo.jpg", "notes.txt")))
	waitFor(`window.sent === 1`)
	do(pickOnPanel(copySample(t, dir, "receipt.png", "second.png")))
	waitFor(`window.sent === 2`)
	// A pick with nothing to send doesn't start the upload again.
	do(pickOnPanel(copySample(t, dir, "not-a-photo.jpg", "list.txt")))
	waitFor(`document.querySelector("#parts-receipts [data-left]").textContent.includes("list.txt")`)
	if sent := evalString(t, ctx, `String(window.sent)`); sent != "2" {
		t.Errorf("the upload started %s times, want 2", sent)
	}
	want := "Left out notes.txt: it isn't a JPEG, PNG, HEIC or PDF file. Left out list.txt: it isn't a JPEG, PNG, HEIC or PDF file."
	if got := evalString(t, ctx, panelMessages); got != want {
		t.Errorf("while sending the page says %q, want %q", got, want)
	}

	// The upload arrives.
	do(chromedp.Evaluate[chromedp.Void](`HTMLFormElement.prototype.submit.call(document.querySelector("#parts-receipts"))`),
		chromedp.WaitVisible(chromedp.CSS(`#parts-receipts .rcard:nth-child(2)`)))
	waitFor(`document.readyState === "complete"`)
	if got := evalString(t, ctx, panelMessages); got != want {
		t.Errorf("after sending the page says %q, want %q", got, want)
	}
}

func TestInABrowserPartsReceiptsAreSentWhenTheBrowserHasNoStorage(t *testing.T) {
	needsVips(t)
	ctx, _, _, panel := panelInChrome(t)
	dir := t.TempDir()
	files := []string{
		copySample(t, dir, "receipt.png", "scan.png"),
		copySample(t, dir, "not-a-photo.jpg", "notes.txt"),
	}
	// A browser that blocks storage throws when the page asks for it.
	blockStorage := chromedp.Func(func(ctx context.Context, tg *chromedp.Target) error {
		_, err := cdp.Call(ctx, tg, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{
			Source: `Object.defineProperty(window, "sessionStorage", { get() { throw new DOMException("blocked", "SecurityError"); } })`,
		})
		return err
	})
	wait, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := chromedp.Do(wait, blockStorage, chromedp.Navigate(panel),
		chromedp.WaitVisible(chromedp.CSS(`#parts-receipts`)),
		pickOnPanel(files...),
		chromedp.WaitVisible(chromedp.CSS(`#parts-receipts .rcard`))); err != nil {
		t.Fatalf("the good photo was not sent: %v", err)
	}
}

// pdfText is the text in pdf as pdftotext reads it, line by line as laid
// out on the page, with runs of white space collapsed to one space. With no
// pdftotext on the computer the test is skipped, except in CI, where it
// fails.
func pdfText(t *testing.T, pdf []byte, options ...string) string {
	t.Helper()
	tool, err := exec.LookPath("pdftotext")
	if err != nil {
		if os.Getenv("CI") == "" {
			t.Skipf("no pdftotext to read the PDF: %v", err)
		}
		t.Fatalf("find pdftotext: %v", err)
	}
	file := filepath.Join(t.TempDir(), "printout.pdf")
	if err := os.WriteFile(file, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	args := append([]string{"-layout"}, options...)
	out, err := exec.Command(tool, append(args, file, "-")...).Output()
	if err != nil {
		t.Fatalf("pdftotext: %v", err)
	}
	return strings.Join(strings.Fields(string(out)), " ")
}
