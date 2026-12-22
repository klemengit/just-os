package update

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// fakeAUR is a checker on a map of packages. Dependencies named "sys*" count
// as installed or official. yes lists the packages the user says y to.
type fakeAUR struct {
	pkgs      map[string]aurInfo
	providers map[string][]string
	yes       []string
	asked     []string
	afterAsk  func()
	err       error
}

func (f *fakeAUR) checker() checker {
	return checker{
		info: func(names []string) (map[string]aurInfo, error) {
			m := map[string]aurInfo{}
			for _, n := range names {
				if in, ok := f.pkgs[n]; ok {
					m[n] = in
				}
			}
			return m, f.err
		},
		providers: func(d string) ([]string, error) { return f.providers[d], nil },
		missing: func(deps []string) []string {
			return slices.DeleteFunc(slices.Clone(deps), func(d string) bool { return strings.HasPrefix(d, "sys") })
		},
		ask: func(q string) bool {
			f.asked = append(f.asked, q)
			if f.afterAsk != nil {
				f.afterAsk()
			}
			return slices.ContainsFunc(f.yes, func(n string) bool { return strings.Contains(q, " "+n+" ") })
		},
		now: func() time.Time { return now },
	}
}

func pkg(name string, age time.Duration, deps ...string) aurInfo {
	return aurInfo{Name: name, Version: "2-1", Maintainer: "a", LastModified: now.Add(-age).Unix(), Depends: deps}
}

func aurSet(ps ...aurInfo) map[string]aurInfo {
	m := map[string]aurInfo{}
	for _, p := range ps {
		m[p.Name] = p
	}
	return m
}

const old = 30 * 24 * time.Hour

func heldNames(hs []Held) (ns []string) {
	for _, h := range hs {
		ns = append(ns, h.Name)
	}
	return ns
}

func TestVetDependencies(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", "")
	build := pkg("build", old)
	build.MakeDepends = []string{"mid>=1"}
	check := pkg("check", old)
	check.CheckDepends = []string{"young"}
	f := &fakeAUR{
		pkgs: aurSet(pkg("plain", old, "sysfoo>=2"), build, check, pkg("mid", old, "young"),
			pkg("young", time.Hour*5), pkg("virt", old, "thing"), pkg("thing-a", old), pkg("thing-b", time.Hour*5),
			pkg("loop", old, "loop2"), pkg("loop2", old, "loop"), pkg("lost", old, "nowhere")),
		providers: map[string][]string{"thing": {"thing-a", "thing-b"}},
	}
	ok, held, _, err := f.checker().vet([]string{"plain", "build", "check", "virt", "loop", "lost", "gone"}, nil, "Install %s anyway?")
	if err != nil || !reflect.DeepEqual(ok, []string{"plain", "loop"}) {
		t.Fatalf("ok %v, err %v", ok, err)
	}
	if !reflect.DeepEqual(heldNames(held), []string{"build", "check", "virt", "lost", "gone"}) {
		t.Fatalf("held %v", held)
	}
	if held[0].Why != "needs young from the AUR (changed 5 hours ago)" || held[2].Why != "needs thing-b from the AUR (changed 5 hours ago)" {
		t.Fatalf("reasons %v", held)
	}
	// one question each; none for a package that is not in the AUR
	if len(f.asked) != 4 {
		t.Fatalf("asked %v", f.asked)
	}
}

func TestVetAsksPerPackage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", "")
	f := &fakeAUR{pkgs: aurSet(pkg("x", time.Hour), pkg("y", time.Hour), pkg("z", old)), yes: []string{"y"}}
	ok, held, _, _ := f.checker().vet([]string{"x", "y", "z"}, nil, "Update %s anyway?")
	if !reflect.DeepEqual(ok, []string{"y", "z"}) || !reflect.DeepEqual(heldNames(held), []string{"x"}) {
		t.Fatalf("ok %v, held %v", ok, held)
	}
}

func TestVetChecksAgain(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", "")
	f := &fakeAUR{pkgs: aurSet(pkg("x", time.Hour), pkg("needsdep", old, "dep"), pkg("dep", old), pkg("z", old)), yes: []string{"x"}}
	f.afterAsk = func() { // while the question is open, dep changes
		d := f.pkgs["dep"]
		d.LastModified++
		f.pkgs["dep"] = d
	}
	ok, held, _, _ := f.checker().vet([]string{"x", "needsdep", "z"}, nil, "Update %s anyway?")
	if !reflect.DeepEqual(ok, []string{"x", "z"}) || !reflect.DeepEqual(heldNames(held), []string{"needsdep"}) {
		t.Fatalf("ok %v, held %v", ok, held)
	}
	f.afterAsk = func() { f.err = errors.New("offline") }
	if ok, held, _, err := f.checker().vet([]string{"x", "z"}, nil, "Update %s anyway?"); err != nil || len(ok) != 0 || len(held) != 2 {
		t.Fatalf("offline at the second check: ok %v, held %v, err %v", ok, held, err)
	}
}

// fakeTools puts a yay and a pacman on PATH; yay logs its arguments.
func fakeTools(t *testing.T, qua, qm string) (log func() string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	script := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	script("yay", "[ \"$1\" = -Qua ] && { printf '"+qua+"'; exit 0; }\necho \"$*\" >> \""+dir+"/log\"\n")
	script("pacman", "[ \"$1\" = -Qmq ] && { printf '"+qm+"' | cut -d' ' -f1; exit 0; }\nprintf '"+qm+"'\n")
	return func() string {
		b, _ := os.ReadFile(filepath.Join(dir, "log"))
		return strings.TrimSpace(string(b))
	}
}

func TestGatherAUR(t *testing.T) {
	log := fakeTools(t, `good 1-1 -> 2-1\nbad 1-1 -> 2-1\nign 1-1 -> 2-1 [ignored]\n`, `good 2-1\nbad 1-1\nlocal 1-1\n`)
	saveMaintainers(map[string]string{"good": "a", "bad": "before"})
	f := &fakeAUR{pkgs: aurSet(pkg("good", old), pkg("bad", old), pkg("ign", old))}
	p, ok := f.checker().gatherAUR(true)
	if !ok || len(f.asked) != 0 || log() != "" {
		t.Fatalf("dry run asked %v, ran %q", f.asked, log())
	}
	p, ok = f.checker().gatherAUR(false)
	if !ok || !reflect.DeepEqual(p.ok, []string{"good"}) || !reflect.DeepEqual(heldNames(p.held), []string{"bad"}) {
		t.Fatalf("ok %v, held %v", p.ok, p.held)
	}
	if log() != "" {
		t.Fatalf("gathering must install nothing, yay ran with %q", log())
	}
	if m := marksFor(p.ps, p.ok); !reflect.DeepEqual(m, []bool{true, false}) {
		t.Fatalf("marks %v", m)
	}
}

func TestApplyChoice(t *testing.T) {
	marks := []bool{true, false, true}
	tests := []struct {
		in   string
		want []bool
		done bool
		bad  string
	}{
		{"", []bool{true, false, true}, true, ""},
		{"n", []bool{false, false, false}, true, ""},
		{"1 2", []bool{false, true, true}, false, ""},
		{"2,3", []bool{true, true, false}, false, ""},
		{"1 1", []bool{true, false, true}, false, ""},
		{"4", []bool{true, false, true}, false, "4"},
		{"1 x", []bool{true, false, true}, false, "x"},
	}
	for _, tc := range tests {
		got, done, bad := applyChoice(tc.in, marks)
		if !reflect.DeepEqual(got, tc.want) || done != tc.done || bad != tc.bad {
			t.Errorf("%q: got %v %v %q", tc.in, got, done, bad)
		}
	}
	if !reflect.DeepEqual(marks, []bool{true, false, true}) {
		t.Error("the input marks must not change")
	}
	ps := []pending{{"a", "1", "2"}, {"b", "1", "2"}, {"c", "1", "2"}}
	if got := chosenNames(ps, marks); !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Errorf("chosen %v", got)
	}
	nc := notChosen(ps, []string{"a"}, []Held{{"b", "x"}})
	if !reflect.DeepEqual(heldNames(nc), []string{"b", "c"}) {
		t.Errorf("notChosen %v", nc)
	}
}

func TestCommandLines(t *testing.T) {
	if got := strings.Join(pacmanArgs(), " "); got != "sudo pacman -Syu --noconfirm" {
		t.Error(got)
	}
	want := "yay -S --noconfirm --answerdiff None --answerclean None --answeredit None --removemake aur/a aur/b"
	if got := strings.Join(yayArgs([]string{"a", "b"}), " "); got != want {
		t.Error(got)
	}
	if got := summary(3, 1, true, true); got != "3 repo, 1 AUR, firmware (restart to finish it)" {
		t.Error(got)
	}
}

func TestInstallNew(t *testing.T) {
	log := fakeTools(t, "", `good 2-1\ndep 9-1\n`)
	f := &fakeAUR{pkgs: aurSet(pkg("good", old, "dep"), pkg("dep", old), pkg("young", time.Hour))}
	skipped, err := f.checker().install([]string{"young", "good"})
	if err != nil || !reflect.DeepEqual(heldNames(skipped), []string{"young"}) {
		t.Fatalf("skipped %v, err %v", skipped, err)
	}
	if log() != "-S --needed aur/good" {
		t.Fatalf("yay ran with %q", log())
	}
	// new packages, the dependency too, are recorded; the skipped one is not
	if m := loadMaintainers(); !reflect.DeepEqual(m, map[string]string{"good": "a", "dep": "a"}) {
		t.Fatalf("maintainers %v", m)
	}
	f.err = errors.New("offline")
	if skipped, err := f.checker().install([]string{"good"}); err != nil || len(skipped) != 1 || log() != "-S --needed aur/good" {
		t.Fatalf("offline: skipped %v, err %v", skipped, err)
	}
}

func TestToRecord(t *testing.T) {
	info := aurSet(pkg("done", old), pkg("notyet", old), pkg("new", old), pkg("other", old))
	got := toRecord("done 2-1\nnotyet 1-1\nnew 1-1\nlocal 1-1\n", info, map[string]string{"done": "z", "notyet": "z"})
	if !reflect.DeepEqual(got, []string{"done", "new"}) {
		t.Fatal(got)
	}
}

func TestDeclinedMaintainerIsNotStored(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "pacman"), []byte("#!/bin/sh\necho 'a 2-1'\necho 'b 2-1'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	if err := saveMaintainers(map[string]string{"a": "old", "b": "old"}); err != nil {
		t.Fatal(err)
	}
	info := map[string]aurInfo{"a": {Name: "a", Version: "2-1", Maintainer: "new"}, "b": {Name: "b", Version: "2-1", Maintainer: "new"}}
	recordInstalled(info, []Held{{"a", "maintainer changed"}})
	if m := loadMaintainers(); m["a"] != "old" || m["b"] != "new" {
		t.Errorf("stored %v, want a old and b new", m)
	}
}
