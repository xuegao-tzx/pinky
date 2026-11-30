package ui

import "testing"

func TestStandbyWebViewLeavesOnePixel(t *testing.T) {
	left, top := standbyOrigin()
	if left >= 0 || top >= 0 {
		t.Fatalf("standby covers the page: %v,%v", left, top)
	}
	if left+browserViewportW != 1 || top+browserViewportH != 1 {
		t.Fatalf("standby does not keep a one-pixel overlap: %v,%v", left, top)
	}
}

func TestNavSettledLeavesAboutBlank(t *testing.T) {
	if navSettled("about:blank", "about:blank", "https://example.com", "complete", false) {
		t.Fatal("about:blank counted as the loaded page")
	}
	if navSettled("about:blank", "https://example.com/", "https://example.com", "loading", false) {
		t.Fatal("a page that is still loading counted as finished")
	}
	if !navSettled("about:blank", "https://example.com/", "https://example.com", "complete", false) {
		t.Fatal("the loaded page was not accepted")
	}
	if !navSettled("about:blank", "https://login.example/callback", "https://example.com/start", "interactive", true) {
		t.Fatal("a redirect was not accepted")
	}
	if navSettled("https://example.com/", "https://example.com/", "", "complete", false) {
		t.Fatal("reload counted as finished before it started")
	}
	if !navSettled("https://example.com/", "https://example.com/", "", "complete", true) {
		t.Fatal("reload that started was not accepted")
	}
	if shownURL("about:blank") != "" || shownURL("https://example.com") != "https://example.com" {
		t.Fatal("shownURL")
	}
}

func TestFocusTabSelectsTheAskedTab(t *testing.T) {
	h := &browserHost{tabs: []*browserTab{{id: "tab1"}, {id: "tab2"}}}
	if err := h.focusTab("tab2"); err != nil {
		t.Fatal(err)
	}
	if got := h.activeTab(); got == nil || got.id != "tab2" {
		t.Fatalf("active %+v", got)
	}
	if err := h.focusTab(""); err != nil {
		t.Fatal(err)
	}
	if got := h.activeTab(); got == nil || got.id != "tab2" {
		t.Fatalf("empty id changed the tab: %+v", got)
	}
	if err := h.focusTab("missing"); err == nil {
		t.Fatal("missing tab was accepted")
	}
}
