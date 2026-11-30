package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/DIYgod/pinky/internal/deskweb"
)

// browserHost is the browser embedded in Pinky's window. Each tab is a
// native web view (WKWebView on macOS) sharing the default website data
// store, so cookies and the login survive quitting Pinky.
// browserViewport is the size the web view keeps while another page is
// showing, so a snapshot and a click still have a layout.
const (
	browserViewportW = 1280
	browserViewportH = 800
)

type browserHost struct {
	mu     sync.Mutex
	win    *mygo.Window
	tabs   []*browserTab
	active int
	next   int
	// poke asks the window to lay the web view out again.
	poke func()
	// ui runs a WebKit call on the window's thread.
	ui func(ctx context.Context, fn func()) error
	// show opens the Browser page when the web view is still 0×0.
	show func(ctx context.Context) error
}

type browserTab struct {
	id    string
	view  *mygo.WebView
	url   string
	title string
}

func newBrowserHost(win *mygo.Window) (*browserHost, error) {
	h := &browserHost{win: win}
	if _, err := h.NewTab(context.Background(), ""); err != nil {
		return nil, err
	}
	return h, nil
}

func (h *browserHost) activeTab() *browserTab {
	if len(h.tabs) == 0 {
		return nil
	}
	if h.active < 0 || h.active >= len(h.tabs) {
		h.active = 0
	}
	return h.tabs[h.active]
}

func (h *browserHost) find(id string) *browserTab {
	id = strings.TrimSpace(id)
	if id == "" {
		return h.activeTab()
	}
	for _, t := range h.tabs {
		if t.id == id {
			return t
		}
	}
	return nil
}

func (h *browserHost) Tabs(context.Context) ([]deskweb.Tab, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.tabsLocked(), nil
}

func (h *browserHost) tabsLocked() []deskweb.Tab {
	out := make([]deskweb.Tab, len(h.tabs))
	for i, t := range h.tabs {
		out[i] = deskweb.Tab{ID: t.id, URL: t.pageURL(), Title: t.pageTitle(), Active: i == h.active}
	}
	return out
}

func (h *browserHost) NewTab(ctx context.Context, raw string) (deskweb.Tab, error) {
	h.mu.Lock()
	h.next++
	id := fmt.Sprintf("tab%d", h.next)
	raw = strings.TrimSpace(raw)
	view, err := h.win.NewWebView(mygo.WebViewOptions{URL: raw})
	if err != nil {
		h.mu.Unlock()
		return deskweb.Tab{}, err
	}
	t := &browserTab{id: id, view: view, url: raw}
	h.tabs = append(h.tabs, t)
	h.active = len(h.tabs) - 1
	h.mu.Unlock()
	if raw != "" {
		if page, nerr := h.Content(ctx, id); nerr == nil {
			h.mu.Lock()
			t.url, t.title = page.URL, page.Title
			h.mu.Unlock()
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return deskweb.Tab{ID: id, URL: t.url, Title: t.title, Active: true}, nil
}

func (h *browserHost) CloseTab(_ context.Context, id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.tabs) <= 1 {
		return fmt.Errorf("the last tab stays open")
	}
	for i, t := range h.tabs {
		if t.id != id && id != "" {
			continue
		}
		if id == "" && i != h.active {
			continue
		}
		t.view.Destroy()
		h.tabs = append(h.tabs[:i], h.tabs[i+1:]...)
		if h.active >= len(h.tabs) {
			h.active = len(h.tabs) - 1
		}
		return nil
	}
	return fmt.Errorf("no tab %s", id)
}

func (h *browserHost) SwitchTab(_ context.Context, id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, t := range h.tabs {
		if t.id == id {
			h.active = i
			return nil
		}
	}
	return fmt.Errorf("no tab %s", id)
}

func (h *browserHost) Navigate(ctx context.Context, id, raw string) (deskweb.Page, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return deskweb.Page{}, fmt.Errorf("empty url")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	if _, err := h.ensureShown(ctx, id); err != nil {
		return deskweb.Page{}, err
	}
	t := h.with(id)
	if t == nil {
		return deskweb.Page{}, fmt.Errorf("no tab")
	}
	if err := h.onUI(ctx, func() error { return t.view.Page().LoadURL(raw) }); err != nil {
		return deskweb.Page{}, err
	}
	if err := waitNav(ctx, t.view.Page(), raw); err != nil {
		return deskweb.Page{}, err
	}
	return h.Content(ctx, t.id)
}

func (h *browserHost) Back(ctx context.Context, id string) (deskweb.Page, error) {
	if _, err := h.ensureShown(ctx, id); err != nil {
		return deskweb.Page{}, err
	}
	t := h.with(id)
	if t == nil {
		return deskweb.Page{}, fmt.Errorf("no tab")
	}
	if err := h.onUI(ctx, func() error { t.view.Page().GoBack(); return nil }); err != nil {
		return deskweb.Page{}, err
	}
	if err := waitNav(ctx, t.view.Page(), ""); err != nil {
		return deskweb.Page{}, err
	}
	return h.Content(ctx, t.id)
}

func (h *browserHost) Forward(ctx context.Context, id string) (deskweb.Page, error) {
	if _, err := h.ensureShown(ctx, id); err != nil {
		return deskweb.Page{}, err
	}
	t := h.with(id)
	if t == nil {
		return deskweb.Page{}, fmt.Errorf("no tab")
	}
	if err := h.onUI(ctx, func() error { t.view.Page().GoForward(); return nil }); err != nil {
		return deskweb.Page{}, err
	}
	if err := waitNav(ctx, t.view.Page(), ""); err != nil {
		return deskweb.Page{}, err
	}
	return h.Content(ctx, t.id)
}

func (h *browserHost) Reload(ctx context.Context, id string) (deskweb.Page, error) {
	if _, err := h.ensureShown(ctx, id); err != nil {
		return deskweb.Page{}, err
	}
	t := h.with(id)
	if t == nil {
		return deskweb.Page{}, fmt.Errorf("no tab")
	}
	if err := h.onUI(ctx, func() error { t.view.Page().Reload(); return nil }); err != nil {
		return deskweb.Page{}, err
	}
	if err := waitNav(ctx, t.view.Page(), ""); err != nil {
		return deskweb.Page{}, err
	}
	return h.Content(ctx, t.id)
}

func (h *browserHost) onUI(ctx context.Context, fn func() error) error {
	if h.ui == nil {
		return fn()
	}
	var err error
	if callErr := h.ui(ctx, func() { err = fn() }); callErr != nil {
		return callErr
	}
	return err
}

func (h *browserHost) Content(ctx context.Context, id string) (deskweb.Page, error) {
	t := h.with(id)
	if t == nil {
		return deskweb.Page{}, fmt.Errorf("no tab")
	}
	raw, err := t.view.Page().EvalContext(ctx, contentJS)
	if err != nil {
		u, title := t.pageURL(), t.pageTitle()
		return deskweb.Page{URL: u, Title: title}, nil
	}
	page, err := pageFromEval(raw)
	if err != nil {
		return deskweb.Page{URL: t.pageURL(), Title: t.pageTitle()}, nil
	}
	if blankURL(page.URL) {
		page.URL = ""
	}
	if blankURL(page.Title) {
		page.Title = ""
	}
	h.mu.Lock()
	t.url, t.title = page.URL, page.Title
	h.mu.Unlock()
	return page, nil
}

func (h *browserHost) Click(ctx context.Context, id, selector, text string) (deskweb.Page, error) {
	t, err := h.ensureShown(ctx, id)
	if err != nil {
		return deskweb.Page{}, err
	}
	expr := fmt.Sprintf(clickJS, jsString(selector), jsString(text))
	raw, err := t.view.Page().EvalContext(ctx, expr)
	if err != nil {
		return deskweb.Page{}, err
	}
	if s, _ := raw.(string); s == "missing" || fmt.Sprint(raw) == "missing" {
		return deskweb.Page{}, fmt.Errorf("no element %s%s", selector, text)
	}
	waitNav(ctx, t.view.Page(), "")
	return h.Content(ctx, t.id)
}

func (h *browserHost) Type(ctx context.Context, id, selector, text, value string) (deskweb.Page, error) {
	t, err := h.ensureShown(ctx, id)
	if err != nil {
		return deskweb.Page{}, err
	}
	expr := fmt.Sprintf(typeJS, jsString(selector), jsString(text), jsString(value))
	raw, err := t.view.Page().EvalContext(ctx, expr)
	if err != nil {
		return deskweb.Page{}, err
	}
	if fmt.Sprint(raw) == "missing" {
		return deskweb.Page{}, fmt.Errorf("no element %s%s", selector, text)
	}
	return h.Content(ctx, t.id)
}

func (h *browserHost) Scroll(ctx context.Context, id string, dy int) error {
	t, err := h.ensureShown(ctx, id)
	if err != nil {
		return err
	}
	_, err = t.view.Page().EvalContext(ctx, fmt.Sprintf("window.scrollBy(0, %d); 'ok'", dy))
	return err
}

func (h *browserHost) Eval(ctx context.Context, id, expr string) (string, error) {
	t := h.with(id)
	if t == nil {
		return "", fmt.Errorf("no tab")
	}
	raw, err := t.view.Page().EvalContext(ctx, expr)
	if err != nil {
		return "", err
	}
	if s, ok := raw.(string); ok {
		return s, nil
	}
	return fmt.Sprint(raw), nil
}

func (h *browserHost) Screenshot(ctx context.Context, id string) ([]byte, error) {
	t, err := h.ensureShown(ctx, id)
	if err != nil {
		return nil, err
	}
	var last []byte
	deadline := time.Now().Add(2 * time.Second)
	for {
		data, cerr := t.view.CapturePage()
		if cerr != nil {
			return nil, cerr
		}
		if deskweb.ValidPNG(data) {
			return data, nil
		}
		last = data
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("screenshot is empty or not a PNG (%d bytes)", len(last))
		}
		if h.poke != nil {
			h.poke()
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// ensureShown makes id the tab the window lays out, and waits until that
// web view has a non-zero viewport. A page other than Browser keeps one
// at a fixed size; if that is still 0×0, the Browser page is shown.
func (h *browserHost) ensureShown(ctx context.Context, id string) (*browserTab, error) {
	if err := h.focusTab(id); err != nil {
		return nil, err
	}
	t := h.with(id)
	if t == nil {
		return nil, fmt.Errorf("no tab")
	}
	if h.poke != nil {
		h.poke()
	}
	if h.waitSize(ctx, t, 400*time.Millisecond) {
		return t, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if h.show != nil {
		if err := h.show(ctx); err != nil {
			return nil, err
		}
	}
	if h.waitSize(ctx, t, 3*time.Second) {
		return t, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, fmt.Errorf("the embedded browser is 0×0, so it cannot be captured or clicked")
}

func (h *browserHost) waitSize(ctx context.Context, t *browserTab, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if h.hasSize(ctx, t) {
			return true
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			return false
		}
		time.Sleep(40 * time.Millisecond)
	}
}

func (h *browserHost) hasSize(ctx context.Context, t *browserTab) bool {
	if t == nil || t.view == nil || t.view.Page() == nil {
		return false
	}
	raw, err := t.view.Page().EvalContext(ctx, "window.innerWidth + 'x' + window.innerHeight")
	if err != nil {
		return false
	}
	var w, ht int
	if _, err := fmt.Sscanf(fmt.Sprint(raw), "%dx%d", &w, &ht); err != nil {
		return false
	}
	return w > 0 && ht > 0
}

func (h *browserHost) focusTab(id string) error {
	h.mu.Lock()
	t := h.find(id)
	if t == nil {
		h.mu.Unlock()
		return fmt.Errorf("no tab")
	}
	changed := h.activeTab() == nil || h.activeTab().id != t.id
	if changed {
		for i, tab := range h.tabs {
			if tab.id == t.id {
				h.active = i
				break
			}
		}
	}
	h.mu.Unlock()
	if changed && h.poke != nil {
		h.poke()
	}
	return nil
}

func (h *browserHost) with(id string) *browserTab {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.find(id)
}

func (h *browserHost) views() (active *mygo.WebView, tabs []deskweb.Tab) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if t := h.activeTab(); t != nil {
		active = t.view
	}
	return active, h.tabsLocked()
}

func (t *browserTab) pageURL() string {
	if t.view == nil || t.view.Page() == nil {
		return shownURL(t.url)
	}
	if u := t.view.Page().URL(); !blankURL(u) {
		return u
	}
	return shownURL(t.url)
}

func (t *browserTab) pageTitle() string {
	if t.title != "" {
		return t.title
	}
	return t.url
}

func waitNav(ctx context.Context, page *mygo.Page, want string) error {
	start := page.URL()
	deadline := time.Now().Add(20 * time.Second)
	sawLoading := false
	last := start
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		u := page.URL()
		last = u
		ready := pageReady(ctx, page)
		if strings.EqualFold(ready, "loading") {
			sawLoading = true
		}
		if navSettled(start, u, want, ready, sawLoading) {
			return nil
		}
		if time.Now().After(deadline) {
			asked := strings.TrimSpace(want)
			if asked == "" {
				asked = "the address"
			}
			if blankURL(last) {
				return fmt.Errorf("the page stayed on about:blank; it did not open %s", asked)
			}
			return fmt.Errorf("the page did not finish loading (%s)", last)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func pageReady(ctx context.Context, page *mygo.Page) string {
	raw, err := page.EvalContext(ctx, "document.readyState")
	if err != nil {
		return ""
	}
	s, ok := raw.(string)
	if !ok {
		s = fmt.Sprint(raw)
	}
	return strings.Trim(s, `"`)
}

// navSettled reports whether a navigation has left about:blank and finished.
// want is the address that was asked for; empty means back, forward or reload.
func navSettled(start, current, want, ready string, sawLoading bool) bool {
	if !readyDone(ready) || blankURL(current) {
		return false
	}
	want = strings.TrimSpace(want)
	if want != "" && !blankURL(want) {
		if !urlMatches(current, want) && !isHTTP(current) {
			return false
		}
		return blankURL(start) || current != start || sawLoading
	}
	if blankURL(start) {
		return true
	}
	return current != start || sawLoading
}

func readyDone(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "interactive", "complete":
		return true
	default:
		return false
	}
}

func blankURL(raw string) bool {
	u := strings.TrimSpace(raw)
	return u == "" || strings.EqualFold(u, "about:blank")
}

func shownURL(raw string) string {
	if blankURL(raw) {
		return ""
	}
	return raw
}

func urlMatches(current, want string) bool {
	if current == want {
		return true
	}
	return strings.Contains(current, trimScheme(want)) && !blankURL(current)
}

func isHTTP(raw string) bool {
	u := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
}

func trimScheme(s string) string {
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	return s
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func pageFromEval(raw any) (deskweb.Page, error) {
	s, ok := raw.(string)
	if !ok {
		s = fmt.Sprint(raw)
	}
	var body struct {
		URL      string            `json:"url"`
		Title    string            `json:"title"`
		Text     string            `json:"text"`
		Elements []deskweb.Element `json:"elements"`
	}
	if err := json.Unmarshal([]byte(s), &body); err != nil {
		return deskweb.Page{}, err
	}
	return deskweb.Page{URL: body.URL, Title: body.Title, Text: body.Text, Elements: body.Elements}, nil
}

const contentJS = `(() => {
  const els = [...document.querySelectorAll('a,button,input,textarea,select,[role=button]')].slice(0, 80).map((e, i) => ({
    selector: e.id ? '#' + CSS.escape(e.id) : (e.name ? e.tagName.toLowerCase() + '[name=' + e.name + ']' : e.tagName.toLowerCase() + ':nth(' + (i+1) + ')'),
    tag: e.tagName.toLowerCase(),
    text: ((e.innerText || e.getAttribute('aria-label') || e.placeholder || e.value || '') + '').slice(0, 120),
    href: e.href || '',
    value: e.value || ''
  }));
  return JSON.stringify({url: location.href, title: document.title, text: (document.body && document.body.innerText || '').slice(0, 8000), elements: els});
})()`

const clickJS = `(() => {
  const sel = %s, text = %s;
  let el = sel ? document.querySelector(sel) : null;
  if (!el && text) {
    const low = text.toLowerCase();
    el = [...document.querySelectorAll('a,button,input,textarea,select,[role=button]')].find(e => ((e.innerText||e.value||e.placeholder||'')+'').toLowerCase().includes(low));
  }
  if (!el) return 'missing';
  el.click();
  return 'ok';
})()`

const typeJS = `(() => {
  const sel = %s, text = %s, value = %s;
  let el = sel ? document.querySelector(sel) : null;
  if (!el && text) {
    const low = text.toLowerCase();
    el = [...document.querySelectorAll('input,textarea,select')].find(e => ((e.placeholder||e.name||e.getAttribute('aria-label')||'')+'').toLowerCase().includes(low));
  }
  if (!el) return 'missing';
  el.focus();
  el.value = value;
  el.dispatchEvent(new Event('input', {bubbles:true}));
  el.dispatchEvent(new Event('change', {bubbles:true}));
  return 'ok';
})()`
