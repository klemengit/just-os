package bar

import (
	"errors"
	"io"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/just-os/jos/internal/sync"
	"github.com/just-os/jos/internal/update"
)

var def = []byte(demoDefault)

const user = `// my bar
{
  /* block, with a "quote" */
  "include": ["/usr/share/just-os/waybar/config.jsonc"], // trailing
  "modules-left": ["hyprland/workspaces"],
  "modules-center": ["custom/idle", "custom/nightlight", "clock", "custom/pad", "custom/pad"],
  "modules-right": ["custom/nosleep", "custom/shot", "tray", "battery",],
  "expand-left": false,
  "custom/shot": {
    "format": "S", // the symbol
    "exec": "echo http://example.org // not a comment",
    "interval": 5,
    "on-click": "g=$(slurp) && grim -g \"$g\"",
  },
  // last words
}
`

func press(m *Model, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		msg := tea.KeyPressMsg{Text: k, Code: []rune(k)[0]}
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		}
		_, cmd = m.Update(msg)
	}
	return cmd
}

func model(config string) *Model {
	d := NewDemo()
	d.files.Config = []byte(config)
	m := New(d, time.Now())
	m.load()
	return m
}

func saved(t *testing.T, m *Model, config string) string {
	t.Helper()
	out, err := build([]byte(config), def, m.lay)
	if err != nil {
		t.Fatal(err)
	}
	if out == nil {
		return config
	}
	return string(out)
}

func TestOldLayoutByteIdentical(t *testing.T) {
	m := model(user)
	want := Layout{false, []string{"custom/idle", "custom/nightlight"}, nil,
		[]string{"custom/nosleep", "custom/shot", "tray", "battery"}}
	if !m.lay.equal(want) {
		t.Fatalf("got %+v", m.lay)
	}
	got := saved(t, m, user)
	exp := strings.NewReplacer(
		`"modules-left": ["hyprland/workspaces"]`, `"modules-left": ["hyprland/workspaces", "custom/fill", "custom/idle", "custom/nightlight"]`,
		`["custom/idle", "custom/nightlight", "clock", "custom/pad", "custom/pad"]`, `["clock"]`,
		`["custom/nosleep", "custom/shot", "tray", "battery",]`, `["custom/fill", "custom/nosleep", "custom/shot", "tray", "battery"]`,
		`"expand-left": false`, `"expand-left": true`,
	).Replace(user)
	if got != exp {
		t.Errorf("got\n%s\nwant\n%s", got, exp)
	}
}

func TestMirrored(t *testing.T) {
	l := Layout{true, []string{"a"}, []string{"b"}, []string{"c", "d"}}
	want := [3][]string{{"c", "d", fill, "a"}, {clock}, {"b", fill, workspaces}}
	got := l.lists()
	if !slices.EqualFunc(got[:], want[:], slices.Equal[[]string]) || !layoutOf(got).equal(l) {
		t.Errorf("got %v, read back %+v", got, layoutOf(got))
	}
}

func TestMissingListsAndKeys(t *testing.T) {
	m := model("{\n  \"include\": [\"x\"]\n}\n")
	if m.dirty() {
		t.Error("dirty at start")
	}
	if out, _ := build([]byte("{}"), def, m.lay); out != nil {
		t.Errorf("defaults rewritten: %s", out)
	}
	press(m, "w")
	out := saved(t, m, "{\n  // c\n  \"include\": [\"x\"]\n}\n")
	l, c, r := strings.Index(out, "modules-left"), strings.Index(out, "modules-center"), strings.Index(out, "modules-right")
	if !(l > 0 && l < c && c < r && strings.Contains(out, "// c\n")) {
		t.Error(out)
	}
	// no file at all
	cfg, err := build(nil, def, m.lay)
	if _, perr := members(cfg); err != nil || perr != nil || !strings.Contains(string(cfg), "include") {
		t.Error(err, perr, string(cfg))
	}
}

func TestMultilineListKeepsComments(t *testing.T) {
	src := "{\n  \"modules-right\": [\n    // net\n    \"network\",\n    \"battery\"\n  ]\n}\n"
	m := model(src)
	press(m, "l", "J")
	out := saved(t, m, src)
	if !strings.Contains(out, "\n    // net\n    \"custom/fill\",\n    \"battery\",\n    \"network\"\n  ]") {
		t.Error(out)
	}
}

func TestRandomEdits(t *testing.T) {
	m := model(user)
	all := slices.Sorted(slices.Values(m.doc.All))
	keys := []string{"h", "l", "j", "k", "J", "K", "H", "L", "w", "r"}
	for range 3000 {
		press(m, keys[rand.IntN(len(keys))])
		var got []string
		for c := range columns {
			got = append(got, m.column(c)...)
		}
		slices.Sort(got)
		if !slices.Equal(got, all) {
			t.Fatalf("lost or duplicated: %v", got)
		}
		out := saved(t, m, user)
		lists, err := readLists([]byte(out))
		if err != nil || !slices.Equal(lists[1], []string{"clock"}) {
			t.Fatal(err, lists)
		}
		for _, i := range []int{0, 2} {
			n := 0
			for _, id := range lists[i] {
				if id == fill {
					n++
				}
			}
			if n != 1 {
				t.Fatal("fill", lists)
			}
		}
		if back := layoutOf(lists); !back.equal(m.lay) {
			t.Fatalf("read back %+v, want %+v", back, m.lay)
		}
	}
}

func TestMiddleAcrossClock(t *testing.T) {
	m := model(user)
	press(m, "j", "J")
	if !slices.Equal(m.lay.After, []string{"custom/nightlight"}) || m.cur[colMiddle] != 1 {
		t.Fatalf("%+v", m.lay)
	}
	press(m, "K")
	if len(m.lay.After) != 0 || len(m.lay.Before) != 2 {
		t.Fatalf("%+v", m.lay)
	}
}

func TestLabels(t *testing.T) {
	m := New(NewDemo(), time.Now())
	m.load()
	for id, want := range map[string]string{"battery": "", "custom/updates": "", "custom/top": "optional",
		"custom/screenshot": "custom", "custom/notes": "custom", "custom/drives": "new"} {
		if got, _ := m.label(id); got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
	// first run: nothing is new; an overridden default icon is not custom
	d := NewDemo()
	d.files.HaveSeen, d.files.Seen = false, nil
	d.files.Config = []byte(`{"custom/top": {"format": "T"}}`)
	m = New(d, time.Now())
	m.load()
	if got, _ := m.label("custom/top"); got != "optional" || len(m.isNew) != 0 {
		t.Error(got, m.isNew)
	}
}

func TestBroken(t *testing.T) {
	m := model(`{ "modules-left": [ `)
	if m.err == nil {
		t.Fatal("parsed")
	}
	press(m, "s")
	if string(m.files.Config) != `{ "modules-left": [ ` || !strings.Contains(m.Render(72, 22), m.files.ConfigPath) {
		t.Error("broken file touched or not named")
	}
}

func TestSaveRestoresAndKeepsLink(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo.jsonc")
	os.WriteFile(repo, []byte("old"), 0o600)
	s := &Sys{Config: filepath.Join(dir, "config.jsonc"), State: filepath.Join(dir, "state"),
		Restart: func() error { return nil }, Running: func() bool { return true }}
	os.Symlink("repo.jsonc", s.Config)
	check := func(want string) {
		t.Helper()
		b, _ := os.ReadFile(repo)
		fi, _ := os.Lstat(s.Config)
		st, _ := os.Stat(repo)
		if string(b) != want || fi.Mode()&os.ModeSymlink == 0 || st.Mode().Perm() != 0o600 {
			t.Errorf("%q %v %v", b, fi.Mode(), st.Mode())
		}
	}
	if err := s.Save([]byte("new")); err != nil {
		t.Fatal(err)
	}
	check("new")
	if b, _ := os.ReadFile(filepath.Join(s.State, "bar-backup", "config.jsonc")); string(b) != "old" {
		t.Errorf("backup %q", b)
	}
	restarts := 0
	s.Restart = func() error { restarts++; return nil }
	s.Running = func() bool { return false }
	if err := s.Save([]byte("bad")); err == nil || restarts != 2 {
		t.Error(err, restarts)
	}
	check("new")
	s.Restart = func() error { return errors.New("no") }
	if err := s.Save([]byte("bad")); err == nil {
		t.Error("no error")
	}
	check("new")
	// there was no file: none is left behind
	s.Config = filepath.Join(dir, "none.jsonc")
	if err := s.Save([]byte("bad")); err == nil {
		t.Error("no error")
	}
	if _, err := os.Stat(s.Config); !errors.Is(err, os.ErrNotExist) {
		t.Error("new file left behind")
	}
}

func TestRenderFits(t *testing.T) {
	m := New(NewDemo(), time.Now())
	m.load()
	for _, size := range [][2]int{{72, 22}, {104, 28}} {
		for _, keys := range [][]string{nil, {"w"}, {"s"}, {"q"}} {
			press(m, keys...)
			if len(keys) > 0 && keys[0] == "s" {
				m.busy = false
				m.status, m.isErr = strings.Repeat("a long error ", 10), true
			}
			out := m.Render(size[0], size[1])
			lines := strings.Split(out, "\n")
			if len(lines) != size[1] || !strings.Contains(out, "quit") {
				t.Errorf("%v %v: %d lines\n%s", size, keys, len(lines), out)
			}
			for _, l := range lines {
				if lipgloss.Width(l) != size[0] {
					t.Errorf("%v %v: width %d %q", size, keys, lipgloss.Width(l), l)
				}
			}
		}
		m.load()
	}
}

func TestRepoDefault(t *testing.T) {
	b, err := os.ReadFile("../../../config/waybar/config.jsonc")
	if err != nil {
		t.Skip("no checkout")
	}
	d, err := parseDoc(nil, b)
	if err != nil || len(d.All) < 15 || !slices.Contains(d.All, "custom/top") {
		t.Error(err, d.All)
	}
}

func TestVisibilityKnown(t *testing.T) {
	b, err := os.ReadFile("../../../config/waybar/config.jsonc")
	if err != nil {
		t.Skip("no checkout")
	}
	ids, defs, err := definitions(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if _, exec := defs[id]["exec"]; exec {
			if _, ok := visibility[id]; !ok {
				t.Errorf("%s runs a script: add it to visibility", id)
			}
		}
	}
}

func TestReason(t *testing.T) {
	m := model(user)
	for id, want := range map[string]string{"custom/nosleep": "sleep is disabled",
		"custom/shot": "May hide", "battery": ""} {
		m.goTo(colSide, id)
		if got := m.reason(); want == "" && got != "" || !strings.Contains(got, want) {
			t.Errorf("%s: %q", id, got)
		}
	}
}

// The symbols on screen are the ones the bar really shows.
func TestSymbolsMatchSources(t *testing.T) {
	read := func(path string) []byte {
		b, err := os.ReadFile("../../../" + path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	_, defs, err := definitions(read("config/waybar/config.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	// where a script or a command of jos has its symbol
	const inJSON = `"?text"?: ?"([^"]+)"`
	sources := map[string][2]string{
		"custom/idle":       {"bin/jos-idle", inJSON},
		"custom/nightlight": {"bin/jos-nightlight", inJSON},
		"custom/updates":    {"bin/jos-updates", inJSON},
		"custom/nosleep":    {"bin/jos-nosleep", inJSON},
		"custom/recording":  {"bin/jos-record", inJSON},
		"custom/drives":     {"jos/internal/drives/run.go", `out\["text"\], out\["class"\] = "([^"]+)"`},
		"custom/agents":     {"jos/internal/agents/run.go", `const statusIcon = ("[^"]+")`},
		"custom/vpn":        {"jos/internal/vpnhub/run.go", `const statusIcon = ("[^"]+")`},
	}
	for id, k := range known {
		var real []string
		if src, ok := sources[id]; ok {
			for _, m := range regexp.MustCompile(src[1]).FindAllSubmatch(read(src[0]), -1) {
				s := string(m[1])
				if u, err := strconv.Unquote(s); err == nil {
					s = u
				}
				real = append(real, s)
			}
		} else if id != "tray" { // shows the apps' own icons
			for _, key := range []string{"format", "format-wifi", "format-icons"} {
				switch v := defs[id][key].(type) {
				case string:
					real = append(real, v)
				case []any:
					for _, x := range v {
						s, _ := x.(string)
						real = append(real, s)
					}
				}
			}
		} else {
			continue
		}
		if !slices.Contains(real, k[1]) {
			t.Errorf("%s: %U, the bar has %U", id, []rune(k[1]), []rune(strings.Join(real, "")))
		}
	}
}

// repoBar is a config linked into a jos-home clone of a bare "origin", all in
// a temp directory.
type repoBar struct {
	t                    *testing.T
	m                    *Model
	s                    *Sys
	origin, repo, target string
	running              bool
}

func (r *repoBar) git(dir string, args ...string) string {
	r.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		r.t.Fatal(args, string(out))
	}
	return strings.TrimSpace(string(out))
}

func newRepoBar(t *testing.T) *repoBar {
	dir := t.TempDir()
	for k, v := range map[string]string{"HOME": dir, "GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@t", "GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@t",
		"GIT_SSH_COMMAND": "false", "GIT_TERMINAL_PROMPT": "0"} {
		t.Setenv(k, v)
	}
	r := &repoBar{t: t, origin: filepath.Join(dir, "origin.git"), repo: filepath.Join(dir, "jos-home"), running: true}
	r.target = filepath.Join(r.repo, "home", "config.jsonc")
	r.git(dir, "init", "-q", "--bare", "-b", "main", r.origin)
	r.git(dir, "clone", "-q", r.origin, r.repo)
	os.MkdirAll(filepath.Dir(r.target), 0o755)
	os.WriteFile(r.target, []byte(user), 0o644)
	os.WriteFile(filepath.Join(r.repo, "packages"), []byte("# nothing\n"), 0o644)
	r.git(r.repo, "add", ".")
	r.git(r.repo, "commit", "-q", "-m", "start")
	r.git(r.repo, "push", "-q", "-u", "origin", "HEAD:main")
	links := filepath.Join(dir, "waybar")
	os.MkdirAll(links, 0o755)
	r.s = &Sys{Config: filepath.Join(links, "config.jsonc"), State: filepath.Join(dir, "state"), Repo: r.repo,
		Default: filepath.Join(dir, "default.jsonc"),
		Restart: func() error { return nil }, Running: func() bool { return r.running }}
	os.WriteFile(r.s.Default, def, 0o644)
	os.Symlink(r.target, r.s.Config)
	// nothing may be created or renamed beside the link
	os.Chmod(links, 0o500)
	t.Cleanup(func() { os.Chmod(links, 0o755) })
	r.m = New(r.s, time.Now())
	r.m.load()
	return r
}

// run delivers what a command answers, without the spinner's ticks.
func run(m *Model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	for _, c := range cmd().(tea.BatchMsg)[1:] {
		m.Update(c())
	}
}

func (r *repoBar) save() {
	r.t.Helper()
	press(r.m, "w")
	run(r.m, press(r.m, "s"))
	if cur, err := os.Readlink(r.s.Config); err != nil || cur != r.target {
		r.t.Fatal("not a link any more", cur, err)
	}
}

func (r *repoBar) file() string {
	b, _ := os.ReadFile(r.target)
	return string(b)
}

func (r *repoBar) commits() string { return r.git(r.repo, "rev-list", "--count", "HEAD") }

func TestCommitYes(t *testing.T) {
	r := newRepoBar(t)
	os.WriteFile(filepath.Join(r.repo, "packages"), []byte("# changed\n"), 0o644)
	r.git(r.repo, "add", "packages") // staged by someone else
	os.WriteFile(filepath.Join(r.repo, "new"), []byte("x"), 0o644)
	r.save()
	if r.m.ask != askCommit || !strings.Contains(r.m.Render(72, 22), `Commit "Bar: change layout"`) ||
		!strings.Contains(r.m.status, "local changes, not pulled") {
		t.Fatal(r.m.ask, r.m.status)
	}
	run(r.m, press(r.m, "y"))
	if got := r.git(r.repo, "show", "--name-only", "--format=%s", "HEAD"); got != "Bar: change layout\n\nhome/config.jsonc" {
		t.Error(got, r.m.status)
	}
	if got := r.git(r.repo, "status", "--porcelain"); got != "M  packages\n?? new" {
		t.Errorf("%q", got)
	}
	if r.git(r.origin, "rev-list", "--count", "main") != "1" {
		t.Error("pushed")
	}
}

func TestCommitNoAndNoChange(t *testing.T) {
	r := newRepoBar(t)
	r.save()
	if r.m.ask != askCommit || strings.Contains(r.m.status, "pull") {
		t.Fatal(r.m.ask, r.m.status)
	}
	press(r.m, "n")
	if r.commits() != "1" || r.file() == user || !strings.HasPrefix(r.m.status, "not committed") {
		t.Error(r.m.status)
	}
	// back to what is committed: git sees no change, so no question
	r.git(r.repo, "commit", "-q", "-am", "right")
	r.save()
	if r.m.ask != askCommit {
		t.Fatal("changed file, no question", r.m.status)
	}
	press(r.m, "n")
	r.save()
	if r.m.ask != askNone || r.m.isErr {
		t.Error("question without a change", r.m.status)
	}
}

func TestCommitFails(t *testing.T) {
	r := newRepoBar(t)
	hook := filepath.Join(r.repo, ".git", "hooks", "pre-commit")
	os.MkdirAll(filepath.Dir(hook), 0o755)
	os.WriteFile(hook, []byte("#!/bin/sh\necho hook says no\nexit 1\n"), 0o755)
	r.save()
	saved := r.file()
	run(r.m, press(r.m, "y"))
	if !r.m.isErr || !strings.Contains(r.m.status, "hook says no") || r.file() != saved || r.commits() != "1" {
		t.Error(r.m.status)
	}
}

func TestPullChangedConfig(t *testing.T) {
	r := newRepoBar(t)
	other := filepath.Join(t.TempDir(), "other")
	r.git(r.repo, "clone", "-q", r.origin, other)
	theirs := strings.Replace(user, "// last words", "// from another machine", 1)
	os.WriteFile(filepath.Join(other, "home", "config.jsonc"), []byte(theirs), 0o644)
	r.git(other, "commit", "-q", "-am", "theirs")
	r.git(other, "push", "-q")
	r.save()
	if r.file() != theirs || r.m.ask != askNone || r.m.dirty() || !strings.Contains(r.m.status, "Arrange and save again") {
		t.Fatal(r.m.status, r.file())
	}
	r.save()
	if !strings.Contains(r.file(), "// from another machine") || r.file() == theirs || r.m.ask != askCommit {
		t.Error(r.m.status)
	}
}

func TestPullFails(t *testing.T) {
	r := newRepoBar(t)
	r.git(r.repo, "remote", "set-url", "origin", r.origin+"-gone")
	r.save()
	if r.file() == user || r.m.ask != askCommit || !strings.Contains(r.m.status, "pull:") {
		t.Error(r.m.status)
	}
}

func TestBarFailsInRepo(t *testing.T) {
	r := newRepoBar(t)
	r.running = false
	r.save()
	if !r.m.isErr || r.m.ask != askNone || r.file() != user {
		t.Error(r.m.status)
	}
}

func TestOutsideRepo(t *testing.T) {
	r := newRepoBar(t)
	r.s.Repo = t.TempDir()
	r.git(r.repo, "remote", "set-url", "origin", r.origin+"-gone")
	r.m.load()
	r.save()
	if r.m.ask != askNone || r.m.status != "saved, bar restarted" || r.file() == user || r.commits() != "1" {
		t.Error(r.m.status)
	}
}

// layerBar is a repoBar whose config is linked from a shared layer of jos-home.
func layerBar(t *testing.T) (r *repoBar, layer, own string) {
	r = newRepoBar(t)
	dir := filepath.Dir(r.repo)
	origin := filepath.Join(dir, "base.git")
	layer = filepath.Join(r.repo, "layers", "base")
	r.git(dir, "init", "-q", "--bare", "-b", "main", origin)
	r.git(dir, "clone", "-q", origin, layer)
	r.target = filepath.Join(layer, "home", ".config", "waybar", "config.jsonc")
	os.MkdirAll(filepath.Dir(r.target), 0o755)
	os.WriteFile(r.target, []byte(user), 0o644)
	r.git(layer, "add", ".")
	r.git(layer, "commit", "-q", "-m", "layer")
	r.git(layer, "push", "-q", "-u", "origin", "HEAD:main")
	os.WriteFile(filepath.Join(r.repo, "repos"), []byte(origin+" (layer)\n"), 0o644)
	r.git(r.repo, "add", "repos")
	r.git(r.repo, "commit", "-q", "-m", "layer")
	r.git(r.repo, "push", "-q")
	links := filepath.Join(dir, ".config", "waybar")
	os.MkdirAll(links, 0o755)
	r.s.Config = filepath.Join(links, "config.jsonc")
	os.Symlink(r.target, r.s.Config)
	r.m = New(r.s, time.Now())
	r.m.load()
	return r, layer, filepath.Join(r.repo, "home", ".config", "waybar", "config.jsonc")
}

func (r *repoBar) press(keys ...string) {
	for _, k := range keys {
		run(r.m, press(r.m, k))
	}
}

func (r *repoBar) linked() string {
	l, _ := os.Readlink(r.s.Config)
	return l
}

func TestSaveFromLayer(t *testing.T) {
	r, layer, own := layerBar(t)
	r.press("w", "s")
	if r.linked() != own || r.m.ask != askCommit || !strings.Contains(r.m.status, "now in jos-home") {
		t.Fatal(r.linked(), r.m.status)
	}
	saved, _ := os.ReadFile(own)
	clean := func() {
		t.Helper()
		if st := r.git(layer, "status", "--porcelain"); st != "" || r.file() != user {
			t.Errorf("layer touched: %q", st)
		}
	}
	clean()
	sameAfterSync := func() {
		t.Helper()
		dir := filepath.Dir(r.repo)
		s := &sync.Syncer{Home: dir, Data: r.repo, State: filepath.Join(dir, "state"), Share: dir, Out: io.Discard, Now: time.Now,
			InstallAUR: func(names []string) ([]update.Held, error) { t.Fatal("installs", names); return nil, nil }}
		if err := s.Sync(""); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(r.s.Config); r.linked() != own || string(b) != string(saved) {
			t.Error("sync lost the layout", r.linked())
		}
		clean()
	}
	r.press("n")
	sameAfterSync()
	r.git(r.repo, "add", own)
	r.git(r.repo, "commit", "-q", "-m", "own")
	sameAfterSync()
}

func TestCommitFromLayer(t *testing.T) {
	r, _, _ := layerBar(t)
	r.press("w", "s", "y")
	if got := r.git(r.repo, "show", "--name-only", "--format=%s", "HEAD"); got != "Bar: change layout\n\nhome/.config/waybar/config.jsonc" {
		t.Error(got, r.m.status)
	}
}

func TestLayerBarFails(t *testing.T) {
	r, layer, own := layerBar(t)
	r.running = false
	r.press("w", "s")
	if _, err := os.Lstat(own); !r.m.isErr || r.m.ask != askNone || r.linked() != r.target || !os.IsNotExist(err) {
		t.Error(r.m.status, r.linked(), err)
	}
	if r.file() != user || r.git(layer, "status", "--porcelain") != "" {
		t.Error("layer touched")
	}
}

func TestLayerOwnFileThere(t *testing.T) {
	r, _, own := layerBar(t)
	os.MkdirAll(filepath.Dir(own), 0o755)
	os.WriteFile(own, []byte("mine"), 0o644)
	r.press("w", "s")
	if b, _ := os.ReadFile(own); !r.m.isErr || !strings.Contains(r.m.status, "already has") ||
		string(b) != "mine" || r.linked() != r.target || r.file() != user {
		t.Error(r.m.status)
	}
}

// hang makes the remote an ssh that never answers and returns a check that no
// child of it is left.
func (r *repoBar) hang() (started func(), gone func()) {
	r.t.Helper()
	dir := r.t.TempDir()
	ssh, pidFile := filepath.Join(dir, "ssh"), filepath.Join(dir, "pid")
	os.WriteFile(ssh, []byte("#!/bin/sh\nsleep 60 &\necho $! > "+pidFile+"\nwait\n"), 0o755)
	r.t.Setenv("GIT_SSH_COMMAND", ssh)
	r.t.Setenv("GIT_SSH_VARIANT", "simple")
	r.git(r.repo, "remote", "set-url", "origin", "ssh://nowhere.invalid/repo")
	pid := func() int {
		b, _ := os.ReadFile(pidFile)
		n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
		return n
	}
	wait := func(what string, ok func() bool) {
		r.t.Helper()
		for range 300 {
			if ok() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		r.t.Fatal(what)
	}
	return func() { r.t.Helper(); wait("no pull", func() bool { return pid() > 0 }) },
		func() {
			r.t.Helper()
			wait("ssh child left behind", func() bool {
				st, err := os.ReadFile("/proc/" + strconv.Itoa(pid()) + "/stat")
				return errors.Is(syscall.Kill(pid(), 0), syscall.ESRCH) || err == nil && strings.Contains(string(st), ") Z ")
			})
		}
}

func TestQuitDuringPull(t *testing.T) {
	for _, key := range []string{"q", "esc", "ctrl+c"} {
		r := newRepoBar(t)
		started, gone := r.hang()
		press(r.m, "w")
		work := press(r.m, "s")().(tea.BatchMsg)[1]
		done := make(chan tea.Msg)
		go func() { done <- work() }()
		started()
		if !strings.Contains(r.m.Render(72, 22), "cancel") {
			t.Error("no help for cancelling")
		}
		t0 := time.Now()
		if press(r.m, key) != nil {
			t.Fatal("quit before git stopped")
		}
		_, cmd := r.m.Update(<-done)
		if cmd == nil || cmd() != (tea.QuitMsg{}) || time.Since(t0) > 4*time.Second {
			t.Error(key, "did not quit", time.Since(t0))
		}
		gone()
		if r.file() != user {
			t.Error(key, "saved")
		}
	}
}

func TestQuitAsPullEnds(t *testing.T) {
	r := newRepoBar(t)
	press(r.m, "w")
	work := press(r.m, "s")().(tea.BatchMsg)[1]
	press(r.m, "q")
	if msg := work().(savedMsg); !msg.quit || r.file() != user {
		t.Error("saved after quitting")
	}
}

func TestPullTooSlow(t *testing.T) {
	r := newRepoBar(t)
	_, gone := r.hang()
	r.s.PullLimit = 300 * time.Millisecond
	r.press("w", "s")
	if r.file() == user || r.m.ask != askCommit || !strings.Contains(r.m.status, "no answer in 300ms") {
		t.Error(r.m.status)
	}
	gone()
}

func TestKeysIgnoredWhileWriting(t *testing.T) {
	r := newRepoBar(t)
	tried := false
	r.s.Restart = func() error {
		tried = true
		for _, k := range []string{"q", "esc", "ctrl+c"} {
			if press(r.m, k) != nil {
				t.Error(k, "not ignored")
			}
		}
		if strings.Contains(r.m.Render(72, 22), "cancel") {
			t.Error("offers to cancel")
		}
		return nil
	}
	r.press("w", "s")
	if !tried || r.file() == user || r.m.ask != askCommit {
		t.Error(r.m.status)
	}
}
