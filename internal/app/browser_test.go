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
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"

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

func TestInABrowserSetUpSignOutAndSignInAgain(t *testing.T) {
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

	mu.Lock()
	defer mu.Unlock()
	if len(requests) == 0 {
		t.Fatal("recorded no requests, so the check below proves nothing")
	}
	for _, u := range requests {
		if !strings.HasPrefix(u, a.URL+"/") {
			t.Errorf("a page requested %s, which is not on the app", u)
		}
	}
}
