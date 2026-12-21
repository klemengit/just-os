package selfupdate

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func TestAuthFailure(t *testing.T) {
	for msg, want := range map[string]bool{
		"fatal: could not read Username for 'https://github.com': terminal prompts disabled": true,
		"remote: Repository not found.":                               true,
		"fatal: Authentication failed for 'https://github.com/x/y/'":  true,
		"fatal: Not possible to fast-forward, aborting.":              false,
		"fatal: unable to access: Could not resolve host: github.com": false,
	} {
		if AuthFailure(msg) != want {
			t.Errorf("%q", msg)
		}
	}
}

func TestUpdate(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	tmp := t.TempDir()
	origin := filepath.Join(tmp, "origin")
	os.MkdirAll(origin, 0o755)
	gitIn(t, origin, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(origin, "a"), []byte("1"), 0o644)
	gitIn(t, origin, "add", ".")
	gitIn(t, origin, "commit", "-qm", "one")

	applied := 0
	var out strings.Builder
	u := &Updater{Src: filepath.Join(tmp, "src"), Remote: origin, Out: &out, Apply: func() error { applied++; return nil }}

	// missing checkout: cloned
	if err := u.Update(); err != nil || applied != 1 {
		t.Fatalf("clone: %v %d\n%s", err, applied, out.String())
	}
	// new upstream commit: pulled
	os.WriteFile(filepath.Join(origin, "a"), []byte("2"), 0o644)
	gitIn(t, origin, "commit", "-qam", "two")
	if err := u.Update(); err != nil || applied != 2 {
		t.Fatalf("pull: %v\n%s", err, out.String())
	}
	if b, _ := os.ReadFile(filepath.Join(u.Src, "a")); string(b) != "2" {
		t.Errorf("not pulled: %q", b)
	}
	// local changes: refused
	os.WriteFile(filepath.Join(u.Src, "a"), []byte("mine"), 0o644)
	if err := u.Update(); err == nil || !strings.Contains(err.Error(), "local changes") {
		t.Errorf("want local changes error, got %v", err)
	}
	// a directory that is not a checkout: refused
	other := &Updater{Src: filepath.Join(tmp, "plain"), Remote: origin, Out: &out}
	os.MkdirAll(other.Src, 0o755)
	os.WriteFile(filepath.Join(other.Src, "f"), nil, 0o644)
	if err := other.Update(); err == nil || !strings.Contains(err.Error(), "not a git checkout") {
		t.Errorf("got %v", err)
	}
	// a remote that cannot be read as a private repo: the login hint
	bad := &Updater{Src: filepath.Join(tmp, "new"), Remote: filepath.Join(tmp, "nope"), Out: &out}
	if err := bad.Update(); err == nil {
		t.Error("want error")
	}
}

func TestReloads(t *testing.T) {
	for files, want := range map[string]string{
		"": "", "README.md\njos/main.go": "",
		"config/waybar/config.jsonc\nbin/jos-osd":                        "pkill",
		"config/hypr/hyprland.lua\nconfig/hypr/monitors.lua":             "hyprctl",
		"config/themes/dark/mako\n":                                      "makoctl",
		"config/mako/config\nconfig/waybar/style.css\nconfig/hypr/a.lua": "hyprctl pkill makoctl",
	} {
		var got []string
		for _, c := range reloads(files) {
			got = append(got, c[0])
		}
		if strings.Join(got, " ") != want {
			t.Errorf("reloads(%q) = %v, want %q", files, got, want)
		}
	}
}

// readyUpdater is an updater whose checkout commits the checksum of "binary"
// (edit changes that file first) and whose release serves the bytes bin.
func readyUpdater(t *testing.T, bin string, edit func(sums string) string) *Updater {
	t.Helper()
	if readyArch() == "" {
		t.Skip("no ready-made binary for this platform")
	}
	name := "jos-linux-" + readyArch()
	src := t.TempDir()
	gitIn(t, src, "init", "-q")
	os.MkdirAll(filepath.Join(src, "jos"), 0o755)
	os.MkdirAll(filepath.Join(src, ".github"), 0o755)
	os.WriteFile(filepath.Join(src, "jos/main.go"), []byte("package main"), 0o644)
	gitIn(t, src, "add", "jos")
	gitIn(t, src, "commit", "-qm", "jos")
	tree, err := git(src, "rev-parse", "HEAD:jos")
	if err != nil {
		t.Fatal(err)
	}
	sums := fmt.Sprintf("# tree %s\n%x  %s\n", tree, sha256.Sum256([]byte("binary")), name)
	if edit != nil {
		sums = edit(sums)
	}
	if sums != "" {
		os.WriteFile(filepath.Join(src, SumsFile), []byte(sums), 0o644)
		gitIn(t, src, "add", ".github")
		gitIn(t, src, "commit", "-qm", "sums")
	}
	mux := http.NewServeMux()
	base := "/jos-" + tree[:12] + "/"
	mux.HandleFunc(base+name, func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, bin) })
	// always fits the served binary, like in a release that was replaced
	mux.HandleFunc(base+"SHA256SUMS", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%x  %s\n", sha256.Sum256([]byte(bin)), name)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Updater{Src: src, Releases: srv.URL, tree: tree}
}

func TestFetchReady(t *testing.T) {
	path, err := readyUpdater(t, "binary", nil).fetchReady(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "binary" {
		t.Errorf("content %q", b)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o755 {
		t.Errorf("mode %v", st.Mode())
	}
}

// Every refusal is an error with nothing left behind; build then uses Go.
func TestFetchReadyRefuses(t *testing.T) {
	notFound := readyUpdater(t, "binary", nil)
	notFound.Releases += "/gone"
	for name, c := range map[string]struct {
		u    *Updater
		want string
	}{
		"binary and SHA256SUMS replaced": {readyUpdater(t, "evil", nil), "is not the one in just-os"},
		"no release":                     {notFound, "404"},
		"no committed checksums":         {readyUpdater(t, "binary", func(string) string { return "" }), "has no " + SumsFile},
		"checksums of another tree": {readyUpdater(t, "binary", func(s string) string {
			return "# tree " + strings.Repeat("0", 40) + s[strings.Index(s, "\n"):]
		}), "another version"},
		"other platforms only": {readyUpdater(t, "binary", func(s string) string {
			return strings.ReplaceAll(s, "jos-linux-", "jos-other-")
		}), "is not in " + SumsFile},
	} {
		dir := t.TempDir()
		if _, err := c.u.fetchReady(dir); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", name, err, c.want)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("%s: left %v", name, entries)
		}
	}
}
