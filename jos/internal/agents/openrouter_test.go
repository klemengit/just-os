package agents

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"time"

	tea "charm.land/bubbletea/v2"
)

const testKey = "sk-or-v1-SECRETSECRETSECRET"

// newTestOR builds a client on temp folders, talking to base.
func newTestOR(t *testing.T, base string, env map[string]string) *OR {
	t.Helper()
	dir := t.TempDir()
	return &OR{
		Base:      base,
		HTTP:      newHTTP(),
		ConfigDir: filepath.Join(dir, "config"),
		JosHome:   filepath.Join(dir, "share", "jos-home"),
		Getenv:    func(k string) string { return env[k] },
		Timeout:   2 * time.Second,
		Now:       func() time.Time { return time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC) },
	}
}

// fakeAPI answers like OpenRouter and records the Authorization headers.
func fakeAPI(t *testing.T, seen *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Add(1)
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			http.Error(w, `{"error":{"message":"No auth"}}`, 401)
			return
		}
		switch r.URL.Path {
		case "/credits":
			w.Write([]byte(`{"data":{"total_credits":50,"total_usage":12.5}}`))
		case "/keys":
			if r.URL.Query().Get("offset") == "0" {
				w.Write([]byte(`{"data":[{"usage_daily":0.5},{"usage_daily":0.25}]}`))
			} else {
				w.Write([]byte(`{"data":[]}`))
			}
		case "/activity":
			w.Write([]byte(`{"data":[
{"date":"2026-12-14","model":"today/ignored","usage":9},
{"date":"2026-12-13","model":"a/big","usage":3},
{"date":"2026-12-08","model":"a/big","usage":1},
{"date":"2026-12-07","model":"b/old\u001b[31mred","usage":2},
{"date":"2026-11-20","model":"c/month","usage":4},
{"date":"2026-11-14","model":"d/too-old","usage":7}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestFetch(t *testing.T) {
	var n atomic.Int32
	srv := fakeAPI(t, &n)
	defer srv.Close()
	c := newTestOR(t, srv.URL, map[string]string{orEnvName: testKey})
	cr, err := c.Fetch()
	if err != nil {
		t.Fatal(err)
	}
	if cr.Left != 37.5 || cr.Bought != 50 || cr.Used != 12.5 {
		t.Fatalf("credit %+v", cr)
	}
	if !cr.HasToday || cr.Today != 0.75 {
		t.Fatalf("today %+v", cr)
	}
	// 7 days: Dec 7..13 = 3+1+2; 30 days: from Nov 14.. exclusive of d/too-old? Nov 14 is day -30: included
	if !cr.HasDays || cr.Week != 6 || cr.Month != 17 {
		t.Fatalf("week %v month %v", cr.Week, cr.Month)
	}
	if len(cr.Top) != 2 || cr.Top[0].Name != "a/big" || cr.Top[0].Cost != 4 {
		t.Fatalf("top %+v", cr.Top)
	}
	if got := n.Load(); got != 4 {
		t.Fatalf("calls %d, want 4 (credits, keys x2, activity)", got)
	}
}

func TestFetchPartial(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/credits" {
			w.Write([]byte(`{"data":{"total_credits":5,"total_usage":1}}`))
			return
		}
		http.Error(w, "boom", 500)
	}))
	defer srv.Close()
	c := newTestOR(t, srv.URL, map[string]string{orEnvName: testKey})
	cr, err := c.Fetch()
	if err != nil || cr.Left != 4 || cr.HasToday || cr.HasDays {
		t.Fatalf("%+v %v", cr, err)
	}
}

func TestBadKeyAndNoKey(t *testing.T) {
	var n atomic.Int32
	srv := fakeAPI(t, &n)
	defer srv.Close()
	c := newTestOR(t, srv.URL, map[string]string{orEnvName: "wrong-key"})
	if _, err := c.Fetch(); err != ErrBadKey {
		t.Fatalf("got %v", err)
	}
	before := n.Load()
	c = newTestOR(t, srv.URL, nil)
	if _, err := c.Fetch(); err != ErrNoKey {
		t.Fatalf("got %v", err)
	}
	if n.Load() != before {
		t.Fatalf("a call went out without a key")
	}
	before = n.Load()
	c = newTestOR(t, srv.URL, map[string]string{orEnvName: "bad key\nx"})
	if _, err := c.Fetch(); err != errFormat || n.Load() != before {
		t.Fatalf("got %v", err)
	}
}

func TestServerErrorText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal "+testKey, 500)
	}))
	defer srv.Close()
	c := newTestOR(t, srv.URL, map[string]string{orEnvName: testKey})
	_, err := c.Fetch()
	if err == nil || strings.Contains(describeOR(err), testKey) || !strings.Contains(describeOR(err), "500") {
		t.Fatalf("got %v", err)
	}
}

func TestRedirectNotFollowed(t *testing.T) {
	var other atomic.Int32
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		other.Add(1)
	}))
	defer evil.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+r.URL.Path, http.StatusFound)
	}))
	defer srv.Close()
	c := newTestOR(t, srv.URL, map[string]string{orEnvName: testKey})
	_, err := c.Fetch()
	if err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("got %v", err)
	}
	if other.Load() != 0 {
		t.Fatal("the redirect was followed")
	}
	if err := c.Save(testKey); err == nil {
		t.Fatal("save succeeded through a redirect")
	}
}

func TestSlowReply(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	c := newTestOR(t, srv.URL, map[string]string{orEnvName: testKey})
	c.Timeout = 200 * time.Millisecond
	t0 := time.Now()
	_, err := c.Fetch()
	if err == nil || err.Error() != "timed out" || time.Since(t0) > 2*time.Second {
		t.Fatalf("got %v after %v", err, time.Since(t0))
	}
}

func TestSaveRemoveAndPermissions(t *testing.T) {
	var n atomic.Int32
	srv := fakeAPI(t, &n)
	defer srv.Close()
	c := newTestOR(t, srv.URL, nil)

	if err := c.Save("wrong"); err != ErrBadKey {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(c.KeyFile()); err == nil {
		t.Fatal("a refused key was saved")
	}
	if err := c.Save("  " + testKey + " \n"); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(c.KeyFile())
	di, _ := os.Stat(filepath.Dir(c.KeyFile()))
	if fi.Mode().Perm() != 0o600 || di.Mode().Perm() != 0o700 {
		t.Fatalf("modes file %v dir %v", fi.Mode().Perm(), di.Mode().Perm())
	}
	b, _ := os.ReadFile(c.KeyFile())
	if string(b) != testKey+"\n" {
		t.Fatalf("file %q", b)
	}
	ents, _ := os.ReadDir(filepath.Dir(c.KeyFile()))
	if len(ents) != 1 {
		t.Fatalf("temp file left: %v", ents)
	}
	if c.Source() != SrcFile {
		t.Fatal("source")
	}
	if err := c.Remove(); err != nil || c.Source() != SrcNone {
		t.Fatal("remove")
	}
	if err := c.Remove(); err != nil {
		t.Fatal("remove twice", err)
	}
}

func TestSaveRefusesJosHome(t *testing.T) {
	var n atomic.Int32
	srv := fakeAPI(t, &n)
	defer srv.Close()
	c := newTestOR(t, srv.URL, nil)
	if err := os.MkdirAll(c.JosHome, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(c.ConfigDir, "just-os")
	if err := os.MkdirAll(c.ConfigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(c.JosHome, cfg); err != nil {
		t.Fatal(err)
	}
	err := c.Save(testKey)
	if err == nil || !strings.Contains(err.Error(), "jos-home") {
		t.Fatalf("got %v", err)
	}
	if ents, _ := os.ReadDir(c.JosHome); len(ents) != 0 {
		t.Fatalf("something was written into jos-home: %v", ents)
	}
}

func TestKeyOrder(t *testing.T) {
	c := newTestOR(t, "http://x", map[string]string{orEnvName: "from-env"})
	os.MkdirAll(filepath.Dir(c.KeyFile()), 0o700)
	os.MkdirAll(filepath.Dir(c.APIEnvFile()), 0o700)
	os.WriteFile(c.APIEnvFile(), []byte("export "+orEnvName+"=\"from-apienv\" # x\n"), 0o600)
	if k, s := c.key(); k != "from-env" || s != SrcEnv {
		t.Fatal(k, s)
	}
	c.Getenv = func(string) string { return "" }
	if k, s := c.key(); k != "from-apienv" || s != SrcAPIEnv {
		t.Fatal(k, s)
	}
	os.WriteFile(c.KeyFile(), []byte(" from-file \n"), 0o600)
	if k, s := c.key(); k != "from-file" || s != SrcFile {
		t.Fatal(k, s)
	}
}

func TestParseAPIEnv(t *testing.T) {
	cases := map[string]string{
		"OPENROUTER_MANAGEMENT_KEY=abc":                                                "abc",
		"export OPENROUTER_MANAGEMENT_KEY=abc":                                         "abc",
		"  export   OPENROUTER_MANAGEMENT_KEY = abc  ":                                 "abc",
		`OPENROUTER_MANAGEMENT_KEY="a b c" # note`:                                     "a b c",
		`OPENROUTER_MANAGEMENT_KEY='abc'`:                                              "abc",
		"OPENROUTER_MANAGEMENT_KEY=abc # note":                                         "abc",
		"OPENROUTER_MANAGEMENT_KEY=ab#c":                                               "ab#c",
		"# OPENROUTER_MANAGEMENT_KEY=nope":                                             "",
		"OTHER=1\nOPENROUTER_MANAGEMENT_KEY=first\nOPENROUTER_MANAGEMENT_KEY=second\n": "second",
		"OPENROUTER_MANAGEMENT_KEY_X=abc":                                              "",
		"exportOPENROUTER_MANAGEMENT_KEY=abc":                                          "",
		"OPENROUTER_MANAGEMENT_KEY=$(touch /tmp/pwned)":                                "$(touch /tmp/pwned)",
		`OPENROUTER_MANAGEMENT_KEY="unterminated`:                                      "",
	}
	for in, want := range cases {
		if got := ParseAPIEnv(strings.NewReader(in), orEnvName); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestCleanText(t *testing.T) {
	got := cleanText("evil\x1b[2J‮model\x07name-which-is-very-long", 12)
	if strings.ContainsAny(got, "\x1b\x07‮") || len([]rune(got)) > 12 {
		t.Fatalf("got %q", got)
	}
}

func TestMoney(t *testing.T) {
	for in, want := range map[float64]string{0: "$0.00", 1.234: "$1.23", 0.001: "<$0.01", -2.5: "-$2.50"} {
		if got := money(in); got != want {
			t.Errorf("%v: %q", in, got)
		}
	}
}

// ---- screen ----

type fakeOR struct {
	src   Source
	c     Credit
	err   error
	saved string
}

func (f *fakeOR) Source() Source            { return f.src }
func (f *fakeOR) Fetch() (Credit, error)    { return f.c, f.err }
func (f *fakeOR) Balance() (float64, error) { return f.c.Left, f.err }
func (f *fakeOR) Save(k string) error       { f.saved = k; f.src = SrcFile; return f.err }
func (f *fakeOR) Remove() error             { f.src = SrcNone; return nil }

// fakeDemo is the demo backend without its loading delay.
type fakeDemo struct{ *Demo }

func (fakeDemo) Snapshot() (State, error) {
	st, _ := Parse([]byte(`{"accounts":[{"number":1,"email":"work@example.com","alias":"work","active":true,"usage":{"fiveHour":{"pct":34,"countdown":"2h 5m"},"sevenDay":{"pct":62,"countdown":"3d"}}},{"number":2,"email":"b@example.org","usage":{"fiveHour":{"pct":78},"sevenDay":{"pct":91}}}]}`))
	return st, nil
}

func render(t *testing.T, or Router, w, h int) string {
	t.Helper()
	d := fakeDemo{}
	st, _ := d.Snapshot()
	m := New(d, or, time.Now())
	m.setLoaded(st, nil)
	if or != nil && or.Source() != SrcNone {
		c, err := or.Fetch()
		m.setOR(orMsg{src: or.Source(), c: c, err: err})
	}
	return ansi.Strip(m.Render(w, h))
}

func TestRenderWithAndWithoutKey(t *testing.T) {
	without := render(t, &fakeOR{}, 85, 30)
	nilOR := render(t, nil, 85, 30)
	if strings.Contains(without, "OpenRouter  ") || strings.Contains(without, "credit") {
		t.Fatal("block shown without a key")
	}
	if !strings.Contains(without, "OpenRouter key") {
		t.Fatal("no key hint")
	}
	_ = nilOR
	d := &fakeOR{src: SrcFile, c: Credit{Bought: 50, Used: 12.58, Left: 37.42, HasToday: true, Today: 1.27,
		HasDays: true, Week: 8.91, Month: 31.04, Top: []ModelCost{{"anthropic/claude-sonnet-4.5", 4.2}, {"google/gemini-2.5-pro", 2.31}, {"deepseek/deepseek-chat", 1.05}}}}
	with := render(t, d, 85, 30)
	for _, s := range []string{"OpenRouter", "$37.42 left", "today $1.27", "7d $8.91", "30d $31.04", "claude-sonnet-4.5"} {
		if !strings.Contains(with, s) {
			t.Errorf("missing %q in\n%s", s, with)
		}
	}
	// small window: no panic, still fits
	for _, sz := range [][2]int{{30, 8}, {40, 10}, {60, 12}} {
		out := render(t, d, sz[0], sz[1])
		if n := len(strings.Split(out, "\n")); n != sz[1] {
			t.Errorf("%v: %d lines", sz, n)
		}
	}
}

func TestErrorKeepsAccounts(t *testing.T) {
	out := render(t, &fakeOR{src: SrcFile, err: ErrBadKey}, 85, 30)
	if !strings.Contains(out, "work") || !strings.Contains(out, "5h") || !strings.Contains(out, "not a management key") {
		t.Fatal(out)
	}
}

func TestOpenRouterWithoutCswap(t *testing.T) {
	or := &fakeOR{src: SrcFile, c: Credit{Bought: 10, Left: 4, Used: 6}}
	m := New(NewDemo(), or, time.Now())
	m.setLoaded(State{}, ErrNoCswap)
	m.setOR(orMsg{src: SrcFile, c: or.c})
	out := ansi.Strip(m.Render(85, 20))
	if !strings.Contains(out, "cswap") || !strings.Contains(out, "$4.00 left") {
		t.Fatal(out)
	}
}

func press(m *Model, s string) {
	for _, r := range s {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestKeyPromptFlow(t *testing.T) {
	or := &fakeOR{}
	m := New(NewDemo(), or, time.Now())
	m.setLoaded(State{}, nil)
	press(m, "o")
	if m.mode != modeEntry {
		t.Fatal("no entry mode")
	}
	m.Update(tea.PasteMsg{Content: "  " + testKey + "\r\n"})
	frame := ansi.Strip(m.Render(85, 20))
	if strings.Contains(frame, "SECRET") || strings.Contains(frame, testKey) {
		t.Fatal("the key is on screen")
	}
	if !strings.Contains(frame, "•") && !strings.Contains(frame, "*") {
		t.Fatal("no mask")
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.mode != modeCheck || len(m.field) != 0 || cmd == nil {
		t.Fatalf("mode %v field %d", m.mode, len(m.field))
	}
	msg := m.runBatch(cmd)
	if or.saved != testKey {
		t.Fatalf("saved %q", or.saved)
	}
	m.Update(msg)
	if m.mode != modeNone || m.status != "OpenRouter key saved" {
		t.Fatalf("%v %q", m.mode, m.status)
	}
	// o again: replace or remove
	press(m, "o")
	if m.mode != modeChoice {
		t.Fatal("no choice")
	}
	press(m, "d")
	if m.mode != modeConfirm {
		t.Fatal("no confirm")
	}
	press(m, "n")
	if m.mode != modeNone || or.src == SrcNone {
		t.Fatal("removed without y")
	}
	press(m, "od")
	press(m, "y")
	// the remove runs in a command; run it
	if m.mode != modeCheck {
		t.Fatal("no remove running")
	}
	// Esc cancels entry, empty input changes nothing
	m.mode = modeNone
	or.src = SrcNone
	press(m, "o")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	press(m, "o")
	_, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.mode != modeNone || cmd != nil {
		t.Fatal("empty input did something")
	}
}

// runBatch runs the commands of a batch and returns the orDoneMsg.
func (m *Model) runBatch(cmd tea.Cmd) tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if b, ok := msg.(tea.BatchMsg); ok {
		for _, c := range b {
			if c == nil {
				continue
			}
			if r := c(); r != nil {
				if _, ok := r.(orDoneMsg); ok {
					return r
				}
			}
		}
	}
	return msg
}

func TestKeySourceNote(t *testing.T) {
	m := New(NewDemo(), &fakeOR{src: SrcEnv}, time.Now())
	press(m, "o")
	if m.mode != modeNone || !strings.Contains(m.status, orEnvName) {
		t.Fatalf("%v %q", m.mode, m.status)
	}
}

func TestStatusLine(t *testing.T) {
	line := StatusLine(NewDemo(), &fakeOR{src: SrcFile, c: Credit{Left: 12.3}})
	if !strings.Contains(line, "OpenRouter $12.30 left") || !strings.Contains(line, `"class":"ok"`) {
		t.Fatal(line)
	}
	for _, or := range []Router{&fakeOR{}, &fakeOR{src: SrcFile, err: ErrBadKey}, nil} {
		l := StatusLine(NewDemo(), or)
		if strings.Contains(l, "OpenRouter") {
			t.Fatal(l)
		}
	}
}

// The key must not appear in any output, even when the server echoes it.
func TestNoKeyInOutput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, r.Header.Get("Authorization"), 500)
	}))
	defer srv.Close()
	c := newTestOR(t, srv.URL, map[string]string{orEnvName: testKey})
	var out bytes.Buffer
	out.WriteString(StatusLine(NewDemo(), c))
	m := New(NewDemo(), c, time.Now())
	st, _ := NewDemo().Snapshot()
	m.setLoaded(st, nil)
	cr, err := c.Fetch()
	m.setOR(orMsg{src: SrcEnv, c: cr, err: err})
	out.WriteString(m.Render(85, 20))
	out.WriteString(m.Render(30, 8))
	if err != nil {
		out.WriteString(err.Error() + describeOR(err))
	}
	if bytes.Contains(out.Bytes(), []byte("SECRET")) {
		t.Fatalf("the key leaked:\n%s", out.String())
	}
	_ = context.Background
}
