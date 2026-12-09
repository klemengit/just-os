package extrasmgr

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func yes(string) bool { return true }

func TestRemovalSetRecorded(t *testing.T) {
	prot := map[string]string{"git": "a just-os default", "uv": "used by extra langs"}
	pkgs := []string{"tailscale", "git", "uv", "old"}
	// only what was recorded is a candidate; protected ones stay
	rm, keep, fb := RemovalSet(pkgs, []string{"tailscale", "uv"}, true, prot, yes)
	if fb || !slices.Equal(rm, []string{"tailscale"}) {
		t.Errorf("remove %v fallback %v", rm, fb)
	}
	if len(keep) != 1 || keep[0].Pkg != "uv" || keep[0].Why != "used by extra langs" {
		t.Errorf("keep %v", keep)
	}
	// a record with nothing in it removes nothing
	rm, _, fb = RemovalSet(pkgs, nil, true, prot, yes)
	if len(rm) != 0 || fb {
		t.Errorf("empty record: %v %v", rm, fb)
	}
}

func TestRemovalSetFallback(t *testing.T) {
	prot := map[string]string{"git": "a just-os default"}
	installed := func(p string) bool { return p != "gone" }
	rm, keep, fb := RemovalSet([]string{"a", "git", "gone", "a"}, []string{"ignored"}, false, prot, installed)
	if !fb || !slices.Equal(rm, []string{"a"}) || len(keep) != 1 || keep[0].Pkg != "git" {
		t.Errorf("remove %v keep %v fallback %v", rm, keep, fb)
	}
}

func TestEditList(t *testing.T) {
	in := "# header\nvpn\ntailscale  # work\nlangs\n"
	if got := EditList(in, nil, []string{"tailscale"}); got != "# header\nvpn\nlangs\n" {
		t.Errorf("remove: %q", got)
	}
	if got := EditList(in, []string{"tailscale", "new"}, nil); got != in+"new\n" {
		t.Errorf("add: %q", got)
	}
	if got := EditList("", []string{"vpn"}, nil); got != "vpn\n" {
		t.Errorf("add to empty: %q", got)
	}
	if got := EditList("vpn\n", nil, []string{"vpn"}); got != "" {
		t.Errorf("remove last: %q", got)
	}
	if got := EditList("# vpn\n", nil, []string{"vpn"}); got != "# vpn\n" {
		t.Errorf("comment kept: %q", got)
	}
}

func put(t *testing.T, p, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newMgr(t *testing.T) *Manager {
	root := t.TempDir()
	m := &Manager{Home: root, Data: root + "/data", State: root + "/state", Share: root + "/share", Installed: yes}
	put(t, m.Share+"/packages", "git\n")
	put(t, m.Share+"/extras/a/README", "\nExtra A.\nmore\n")
	put(t, m.Share+"/extras/a/packages", "# c\npa\ngit\nshared\n")
	put(t, m.Share+"/extras/b/packages", "shared\npb\n")
	put(t, m.Share+"/extras/b/uninstall/10-x.sh", "")
	put(t, m.Share+"/extras/b/uninstall/notes.txt", "")
	put(t, m.Share+"/extras/c/README", "C\n")
	return m
}

func TestPlanRemove(t *testing.T) {
	m := newMgr(t)
	put(t, m.Data+"/extras", "a\nb\n")
	put(t, m.Data+"/packages", "pa\n")
	put(t, m.State+"/extras", "a\nb\n")
	// no record for a: fallback to its list minus defaults, own list and extra b
	plans, _ := m.PlanRemove([]string{"a"})
	p := plans[0]
	if !p.Fallback || len(p.Remove) != 0 {
		t.Fatalf("%+v", p)
	}
	want := map[string]string{"git": "a just-os default", "pa": "in your packages file", "shared": "used by extra b"}
	for _, k := range p.Keep {
		if want[k.Pkg] != k.Why {
			t.Errorf("keep %+v", k)
		}
	}
	if len(p.Keep) != 3 {
		t.Errorf("keep %v", p.Keep)
	}
	// removing both: shared is no longer held by b
	put(t, m.State+"/extras.d/a.pkgs", "shared\n")
	plans, _ = m.PlanRemove([]string{"a", "b"})
	if plans[0].Fallback || !slices.Equal(plans[0].Remove, []string{"shared"}) {
		t.Errorf("a: %+v", plans[0])
	}
	if !slices.Equal(plans[1].Scripts, []string{"10-x.sh"}) || !plans[1].Fallback {
		t.Errorf("b: %+v", plans[1])
	}
}

func TestExtrasStatus(t *testing.T) {
	m := newMgr(t)
	put(t, m.Data+"/extras", "# x\na\nb\n")
	put(t, m.State+"/extras", "b\n")
	put(t, m.Data+"/layers/team/extras", "c\n")
	list, _ := m.Extras()
	got := map[string]Status{}
	for _, e := range list {
		got[e.Name] = e.Status
	}
	if got["a"] != Pending || got["b"] != On || got["c"] != Layer {
		t.Errorf("%v", got)
	}
	if list[0].Desc != "Extra A." {
		t.Errorf("desc %q", list[0].Desc)
	}
	put(t, m.Data+"/layers/team/extras", "")
	list, _ = m.Extras()
	if list[2].Status != Off {
		t.Errorf("c %v", list[2].Status)
	}
}

func TestDropFromState(t *testing.T) {
	m := newMgr(t)
	put(t, m.State+"/extras", "a\nb\nc\n")
	m.dropFromState([]string{"b"})
	if got := strings.Fields(read(m.State + "/extras")); !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("%v", got)
	}
}

func TestSettle(t *testing.T) {
	// fake pacman: python-gobject is needed by udiskie, a needs b which stays
	dry := func(set []string) (string, bool) {
		out := ""
		for _, p := range set {
			switch p {
			case "python-gobject":
				out += ":: removing python-gobject breaks dependency 'python-gobject' required by udiskie\n"
			case "libx":
				out += ":: removing libx breaks dependency 'libx.so' required by udiskie\n:: removing libx breaks dependency 'libx.so' required by foo\n"
			}
		}
		if out != "" {
			return out + "error: failed to prepare transaction (could not satisfy dependencies)\n", false
		}
		return strings.Join(append(slices.Clone(set), "orphan"), "\n"), true
	}
	rm, keep, also, msg := Settle([]string{"openconnect", "python-gobject", "libx"}, dry)
	if msg != "" || !slices.Equal(rm, []string{"openconnect"}) || !slices.Equal(also, []string{"orphan"}) {
		t.Errorf("rm %v also %v msg %q", rm, also, msg)
	}
	if len(keep) != 2 || keep[0].Pkg != "python-gobject" || keep[0].Why != "needed by udiskie" || keep[1].Why != "needed by udiskie, foo" {
		t.Errorf("keep %v", keep)
	}
	// only blocked packages: nothing left to remove, no error
	rm, keep, _, msg = Settle([]string{"python-gobject"}, dry)
	if len(rm) != 0 || len(keep) != 1 || msg != "" {
		t.Errorf("all blocked: %v %v %q", rm, keep, msg)
	}
	// a refusal that names no package of the set stays an error
	rm, _, _, msg = Settle([]string{"a"}, func([]string) (string, bool) {
		return "error: target not found: a\n", false
	})
	if msg == "" {
		t.Errorf("refusal lost")
	}
}
