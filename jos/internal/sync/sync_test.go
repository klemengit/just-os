package sync

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/just-os/jos/internal/update"
)

func write(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParseRepos(t *testing.T) {
	got, err := ParseRepos("# c\n\nhttps://x/nvim.git  ~/.config/nvim\nhttps://x/team  (layer)\n")
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
	if got[0].Target != "~/.config/nvim" || got[0].Layer || got[0].Name() != "nvim" {
		t.Errorf("%+v", got[0])
	}
	if !got[1].Layer || got[1].Name() != "team" {
		t.Errorf("%+v", got[1])
	}
	if _, err := ParseRepos("onlyurl\n"); err == nil {
		t.Error("want error for one field")
	}
}

func TestParsePackagesAndHelpers(t *testing.T) {
	got := ParsePackages("# top\nneovim\n git # tail\n\n")
	if strings.Join(got, ",") != "neovim,git" {
		t.Errorf("%v", got)
	}
	if ExpandHome("~/a", "/h") != "/h/a" || ExpandHome("/x", "/h") != "/x" {
		t.Error("ExpandHome")
	}
	if !SameRemote("https://x/a.git/", "https://x/a") || SameRemote("https://x/a", "https://x/b") {
		t.Error("SameRemote")
	}
}

func TestLinkFile(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	src := filepath.Join(repo, "home/.config/a/f.lua")
	write(t, src, "x")

	// new link
	if r, _ := LinkFile(home, ".config/a/f.lua", src, repo, false, "d"); r != LinkNew {
		t.Fatalf("got %s", r)
	}
	if cur, _ := os.Readlink(filepath.Join(home, ".config/a/f.lua")); cur != src {
		t.Fatalf("link %s", cur)
	}
	// again: nothing
	if r, _ := LinkFile(home, ".config/a/f.lua", src, repo, false, "d"); r != LinkOK {
		t.Fatalf("got %s", r)
	}
	// regular file is backed up
	write(t, filepath.Join(home, "b.txt"), "mine")
	r, bak := LinkFile(home, "b.txt", src, repo, false, "d")
	if r != LinkBackup || !strings.HasSuffix(bak, "b.txt.jos-bak-d") {
		t.Fatalf("got %s %s", r, bak)
	}
	if b, _ := os.ReadFile(bak); string(b) != "mine" {
		t.Error("backup content")
	}
	// a link into our checkout is replaced without backup (layer overridden)
	other := filepath.Join(repo, "layers/l/home/b.txt")
	if r, _ := LinkFile(home, "b.txt", other, repo, false, "d"); r != LinkRelink {
		t.Fatalf("got %s", r)
	}
	// a foreign link is backed up
	os.Symlink("/etc/hostname", filepath.Join(home, "c"))
	if r, _ := LinkFile(home, "c", src, repo, false, "d"); r != LinkBackup {
		t.Fatalf("got %s", r)
	}
	// protected stub is never touched
	write(t, filepath.Join(home, ".bashrc"), "stub")
	if r, _ := LinkFile(home, ".bashrc", src, repo, false, "d"); r != LinkSkip {
		t.Fatalf("got %s", r)
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".bashrc")); string(b) != "stub" {
		t.Error("stub changed")
	}
	// the bar files are the user's: a repo may hold them, in place of the stub
	for _, rel := range []string{".config/waybar/config.jsonc", ".config/waybar/style.css"} {
		os.MkdirAll(filepath.Join(home, ".config/waybar"), 0o755)
		write(t, filepath.Join(home, rel), "stub")
		if r, _ := LinkFile(home, rel, src, repo, false, "d"); r != LinkBackup {
			t.Fatalf("%s: got %s", rel, r)
		}
		if cur, _ := os.Readlink(filepath.Join(home, rel)); cur != src {
			t.Errorf("%s -> %q", rel, cur)
		}
	}
	// dry run changes nothing
	write(t, filepath.Join(home, "d.txt"), "keep")
	if r, _ := LinkFile(home, "d.txt", src, repo, true, "d"); r != LinkBackup {
		t.Fatalf("got %s", r)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "d.txt")); string(b) != "keep" {
		t.Error("dry run changed file")
	}
	// a directory in the way fails
	os.MkdirAll(filepath.Join(home, "dir"), 0o755)
	if r, _ := LinkFile(home, "dir", src, repo, false, "d"); r != LinkFail {
		t.Fatalf("got %s", r)
	}
}

func TestMergeHome(t *testing.T) {
	a := []HomeFile{{"x", "/l/x"}, {"y", "/l/y"}}
	b := []HomeFile{{"y", "/p/y"}}
	m := MergeHome(a, b)
	if len(m) != 2 || m[1].Src != "/p/y" {
		t.Errorf("%v", m)
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// End to end with local repos: first sync, second sync changes nothing, a pull
// brings a new commit, a foreign directory at a target is moved away.
func TestSyncEndToEnd(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	os.MkdirAll(home, 0o755)
	nvim := filepath.Join(tmp, "nvim")
	write(t, filepath.Join(nvim, "init.lua"), "-- nvim")
	gitIn(t, nvim, "init", "-q", "-b", "main")
	gitIn(t, nvim, "add", "-A")
	gitIn(t, nvim, "commit", "-qm", "i")

	layer := filepath.Join(tmp, "shared")
	write(t, filepath.Join(layer, "home/.config/x/shared.txt"), "layer")
	write(t, filepath.Join(layer, "home/.config/x/both.txt"), "layer")
	gitIn(t, layer, "init", "-q", "-b", "main")
	gitIn(t, layer, "add", "-A")
	gitIn(t, layer, "commit", "-qm", "i")

	me := filepath.Join(tmp, "me")
	write(t, filepath.Join(me, "repos"), nvim+"  ~/.config/nvim\n"+layer+"  (layer)\n")
	write(t, filepath.Join(me, "home/.config/x/both.txt"), "personal")
	write(t, filepath.Join(me, "home/.bashrc"), "evil")
	write(t, filepath.Join(me, "setup/10-a.sh"), "echo hi > \"$HOME/setup-ran\"; echo me >> \"$HOME/order\"\n")
	write(t, filepath.Join(me, "extras"), "# optional parts\nfoo\n")
	write(t, filepath.Join(me, "update/10-u.sh"), "echo x >> \"$HOME/update-ran\"\n")
	gitIn(t, me, "init", "-q", "-b", "main")
	gitIn(t, me, "add", "-A")
	gitIn(t, me, "commit", "-qm", "i")

	// an extra shipped by just-os: its setup runs before the personal one
	share := filepath.Join(tmp, "share")
	write(t, filepath.Join(share, "extras/foo/setup/10-x.sh"), "echo extra >> \"$HOME/order\"\n")
	write(t, filepath.Join(share, "extras/bar/setup/10-y.sh"), "echo bar >> \"$HOME/order\"\n")
	write(t, filepath.Join(share, "extras/foo/update/10-z.sh"), "echo e >> \"$HOME/update-ran\"\n")

	// something foreign where nvim goes
	write(t, filepath.Join(home, ".config/nvim/old.txt"), "old")

	mk := func(dry bool) (*Syncer, string) {
		var buf bytes.Buffer
		return &Syncer{Home: home, Data: filepath.Join(home, ".local/share/jos-home"),
			State: filepath.Join(home, ".local/state/just-os"), Share: share, DryRun: dry, Out: &buf,
			Now: func() time.Time { return time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC) }}, ""
	}
	out := func(s *Syncer) string { return s.Out.(*bytes.Buffer).String() }

	s, _ := mk(false)
	if err := s.Sync(me); err != nil {
		t.Fatal(err)
	}
	if s.problems != 0 {
		t.Fatal(out(s))
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".config/x/both.txt")); string(b) != "personal" {
		t.Errorf("personal must win: %q\n%s", b, out(s))
	}
	if _, err := os.Stat(filepath.Join(home, ".config/x/shared.txt")); err != nil {
		t.Errorf("layer file missing\n%s", out(s))
	}
	if _, err := os.Stat(filepath.Join(home, ".config/nvim.jos-bak-2026-12-07/old.txt")); err != nil {
		t.Errorf("no backup\n%s", out(s))
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".bashrc")); len(b) != 0 {
		t.Errorf("stub touched")
	}
	if _, err := os.Stat(filepath.Join(home, "setup-ran")); err != nil {
		t.Errorf("setup not run\n%s", out(s))
	}
	if b, _ := os.ReadFile(filepath.Join(home, "order")); string(b) != "extra\nme\n" {
		t.Errorf("extra setup must run once, before personal setup: %q\n%s", b, out(s))
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".local/state/just-os/extras")); string(b) != "foo\n" {
		t.Errorf("extras state: %q", b)
	}

	// second run: nothing changes
	s, _ = mk(false)
	if err := s.Sync(""); err != nil {
		t.Fatal(err)
	}
	if s.changed != 0 || s.problems != 0 {
		t.Errorf("second run changed things:\n%s", out(s))
	}
	if b, _ := os.ReadFile(filepath.Join(home, "update-ran")); string(b) != "e\nx\ne\nx\n" {
		t.Errorf("update scripts (extras first) must run on every sync, got %q\n%s", b, out(s))
	}

	// an unknown extra is a problem; the known ones still apply
	write(t, filepath.Join(me, "extras"), "foo\nnope\n")
	gitIn(t, me, "commit", "-qam", "nope")
	s, _ = mk(false)
	s.Sync("")
	if s.problems != 1 || !strings.Contains(out(s), "extra nope") {
		t.Errorf("want one problem for nope\n%s", out(s))
	}
	// switching an extra on in dry run writes nothing; a real run writes and runs it
	write(t, filepath.Join(me, "extras"), "foo\nbar\n")
	gitIn(t, me, "commit", "-qam", "bar")
	s, _ = mk(true)
	s.Sync("")
	if b, _ := os.ReadFile(filepath.Join(home, ".local/state/just-os/extras")); string(b) != "foo\n" {
		t.Errorf("dry run wrote extras state: %q", b)
	}
	s, _ = mk(false)
	s.Sync("")
	if b, _ := os.ReadFile(filepath.Join(home, ".local/state/just-os/extras")); string(b) != "bar\nfoo\n" {
		t.Errorf("extras state: %q\n%s", b, out(s))
	}
	if b, _ := os.ReadFile(filepath.Join(home, "order")); string(b) != "extra\nme\nbar\n" {
		t.Errorf("order %q\n%s", b, out(s))
	}

	// dry run after a new upstream commit pulls nothing, a real run pulls it
	write(t, filepath.Join(me, "home/.config/x/new.txt"), "n")
	gitIn(t, me, "add", "-A")
	gitIn(t, me, "commit", "-qm", "n")
	s, _ = mk(true)
	s.Sync("")
	if _, err := os.Stat(filepath.Join(home, ".config/x/new.txt")); err == nil {
		t.Error("dry run linked")
	}
	s, _ = mk(false)
	s.Sync("")
	if _, err := os.Stat(filepath.Join(home, ".config/x/new.txt")); err != nil {
		t.Errorf("pull did not bring new file\n%s", out(s))
	}

	// local changes: pull skipped
	write(t, filepath.Join(s.Data, "scratch.txt"), "dirty")
	s, _ = mk(false)
	s.Sync("")
	if !strings.Contains(out(s), "local changes") {
		t.Errorf("want dirty notice\n%s", out(s))
	}

	// only a plugin lock file changed: it is dropped and the pull goes on
	os.Remove(filepath.Join(s.Data, "scratch.txt"))
	write(t, filepath.Join(s.Data, "lazy-lock.json"), "upstream")
	gitIn(t, s.Data, "add", "lazy-lock.json")
	gitIn(t, s.Data, "commit", "-qm", "lock")
	write(t, filepath.Join(s.Data, "lazy-lock.json"), "local")
	s, _ = mk(false)
	s.Sync("")
	if b, _ := os.ReadFile(filepath.Join(s.Data, "lazy-lock.json")); string(b) != "upstream" || strings.Contains(out(s), "local changes") {
		t.Errorf("lock file not dropped (%q)\n%s", b, out(s))
	}
}

func TestSplitLockFiles(t *testing.T) {
	if l, o := splitLockFiles("M lazy-lock.json"); o || len(l) != 1 {
		t.Errorf("got %v %v", l, o)
	}
	if _, o := splitLockFiles("M lazy-lock.json\n M init.lua"); !o {
		t.Error("other change missed")
	}
	if _, o := splitLockFiles("?? lazy-lock.json"); !o {
		t.Error("untracked lock file must count as other")
	}
}

func TestRecordExtras(t *testing.T) {
	bin := t.TempDir()
	write(t, filepath.Join(bin, "pacman"), "#!/bin/sh\n[ \"$2\" = have ]\n")
	os.Chmod(filepath.Join(bin, "pacman"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	share, state := t.TempDir(), t.TempDir()
	write(t, filepath.Join(share, "extras/x/packages"), "have\nnew1\n")
	s := &Syncer{Share: share, State: state}
	rec := RecordPath(state, "x")

	// newly switched on: only the package that was missing is recorded
	s.recordExtras([]string{"x"}, nil)
	if b, _ := os.ReadFile(rec); string(b) != "new1\n" {
		t.Fatalf("fresh: %q", b)
	}
	// already on, with a record: a package added later joins it
	write(t, filepath.Join(share, "extras/x/packages"), "have\nnew1\nnew2\n")
	s.recordExtras([]string{"x"}, []string{"x"})
	if b, _ := os.ReadFile(rec); string(b) != "new1\nnew2\n" {
		t.Fatalf("update: %q", b)
	}
	// already on, no record (set up before records existed): none is made
	os.Remove(rec)
	s.recordExtras([]string{"x"}, []string{"x"})
	if _, err := os.Stat(rec); err == nil {
		t.Fatal("record made for an extra that predates records")
	}
}

func TestPullPersonal(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	tmp := t.TempDir()
	origin, data := tmp+"/origin", tmp+"/data"
	os.MkdirAll(origin, 0o755)
	gitIn(t, origin, "init", "-q", "-b", "main")
	os.WriteFile(origin+"/extras", []byte("vpn\n"), 0o644)
	gitIn(t, origin, "add", ".")
	gitIn(t, origin, "commit", "-q", "-m", "one")
	gitIn(t, tmp, "clone", "-q", origin, data)
	os.WriteFile(origin+"/extras", []byte("vpn\nlangs\n"), 0o644)
	gitIn(t, origin, "commit", "-q", "-am", "two")

	var out strings.Builder
	PullPersonal(data, &out)
	if b, _ := os.ReadFile(data + "/extras"); string(b) != "vpn\nlangs\n" {
		t.Errorf("not pulled: %q (%s)", b, out.String())
	}
}

// Hyprland is reloaded once when a file under ~/.config/hypr changed, and
// config errors are reported as problems.
func TestReloadHypr(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	me := filepath.Join(tmp, "me")
	write(t, filepath.Join(me, "home/.config/hypr/user.lua"), "-- mine")
	write(t, filepath.Join(me, "home/.config/other/x.txt"), "x")
	gitIn(t, me, "init", "-q", "-b", "main")
	gitIn(t, me, "add", "-A")
	gitIn(t, me, "commit", "-qm", "i")

	calls, errs := 0, ""
	mk := func() (*Syncer, *bytes.Buffer) {
		var buf bytes.Buffer
		return &Syncer{Home: home, Data: filepath.Join(home, ".local/share/jos-home"),
			State: filepath.Join(home, ".local/state/just-os"), Share: filepath.Join(tmp, "share"), Out: &buf,
			Now:    func() time.Time { return time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC) },
			Reload: func() (string, error) { calls++; return errs, nil }}, &buf
	}

	s, buf := mk()
	if err := s.Sync(me); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || s.problems != 0 || !strings.Contains(buf.String(), "reload") {
		t.Fatalf("first sync: calls=%d\n%s", calls, buf)
	}
	// nothing changed: no reload
	s, buf = mk()
	s.Sync("")
	if calls != 1 {
		t.Errorf("reloaded without a change\n%s", buf)
	}
	// a change outside hypr: no reload
	write(t, filepath.Join(me, "home/.config/other/y.txt"), "y")
	gitIn(t, me, "add", "-A")
	gitIn(t, me, "commit", "-qm", "y")
	s, buf = mk()
	s.Sync("")
	if calls != 1 {
		t.Errorf("reloaded for a non-hypr file\n%s", buf)
	}
	// new content in a file that is already linked: reload
	write(t, filepath.Join(me, "home/.config/hypr/user.lua"), "-- mine, changed")
	gitIn(t, me, "commit", "-qam", "u")
	s, buf = mk()
	s.Sync("")
	if calls != 2 {
		t.Errorf("not reloaded for a changed linked file\n%s", buf)
	}
	// a new hypr file with a config error: reload, and one problem line
	write(t, filepath.Join(me, "home/.config/hypr/extra.lua"), "bad")
	gitIn(t, me, "add", "-A")
	gitIn(t, me, "commit", "-qm", "e")
	errs = "line 3: oops"
	s, buf = mk()
	s.Sync("")
	if calls != 3 || s.problems != 1 || !strings.Contains(buf.String(), "hyprland config: line 3: oops") {
		t.Errorf("calls=%d problems=%d\n%s", calls, s.problems, buf)
	}
	// dry run never reloads
	write(t, filepath.Join(me, "home/.config/hypr/z.lua"), "z")
	gitIn(t, me, "add", "-A")
	gitIn(t, me, "commit", "-qm", "z")
	s, _ = mk()
	s.DryRun = true
	s.Sync("")
	if calls != 3 {
		t.Error("dry run reloaded")
	}
}

// A skipped AUR package does not stop the rest; its extra's setup waits for it.
func TestSkippedAURPackage(t *testing.T) {
	bin := t.TempDir()
	write(t, filepath.Join(bin, "pacman"), "#!/bin/sh\n[ -e \""+bin+"/have\" ] && [ \"$1\" = -Qq ]\n")
	write(t, filepath.Join(bin, "yay"), "#!/bin/sh\n")
	os.Chmod(filepath.Join(bin, "pacman"), 0o755)
	os.Chmod(filepath.Join(bin, "yay"), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	home, share := t.TempDir(), t.TempDir()
	write(t, filepath.Join(share, "a/packages"), "young\n")
	write(t, filepath.Join(share, "a/setup/10-a.sh"), "touch \"$HOME/a\"\n")
	write(t, filepath.Join(share, "b/packages"), "good\n")
	write(t, filepath.Join(share, "b/setup/10-b.sh"), "touch \"$HOME/b\"\n")
	steps := []step{{"extras/a", filepath.Join(share, "a")}, {"extras/b", filepath.Join(share, "b")}}
	sync := func() (*Syncer, string) {
		var buf bytes.Buffer
		s := &Syncer{Home: home, State: filepath.Join(home, "state"), Out: &buf, Now: time.Now,
			InstallAUR: func(names []string) ([]update.Held, error) {
				if strings.Join(names, " ") != "young good" {
					t.Errorf("names %v", names)
				}
				return []update.Held{{Name: "young", Why: "changed 1 hour ago"}}, nil
			}}
		s.applyPackages(steps)
		s.applySetup(steps)
		return s, buf.String()
	}
	s, out := sync()
	if s.problems != 0 || !strings.Contains(out, "young (AUR) not installed: changed 1 hour ago") || !strings.Contains(out, "good (AUR)") {
		t.Fatalf("%d problems\n%s", s.problems, out)
	}
	if fileExists(filepath.Join(home, "a")) || !fileExists(filepath.Join(home, "b")) {
		t.Fatalf("setup of a must wait, of b must run\n%s", out)
	}
	// installed by a later sync: the setup runs then
	write(t, filepath.Join(bin, "have"), "")
	if _, out := sync(); !fileExists(filepath.Join(home, "a")) {
		t.Fatalf("setup of a did not run later\n%s", out)
	}
}
