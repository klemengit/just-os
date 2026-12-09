package install

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func init() { prefetchEvery = time.Millisecond }

func TestPrefetchLine(t *testing.T) {
	for _, c := range []struct {
		p    Prefetch
		want string
	}{
		{Prefetch{}, ""},
		{Prefetch{State: "running"}, ""}, // packages not worked out yet
		{Prefetch{State: "running", Done: 412e6, Total: 690e6}, "Downloading packages: 412/690 MB"},
		{Prefetch{State: "running", Done: 700e6, Total: 690e6}, "Downloading packages: 690/690 MB"},
		{Prefetch{State: "done", Done: 690e6, Total: 690e6}, "Packages downloaded (690 MB)"},
		{Prefetch{State: "failed", Done: 12e6, Total: 690e6}, ""},
		{Prefetch{State: "skipped"}, ""},
	} {
		if got := c.p.Line(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.p, got, c.want)
		}
	}
}

func TestReadPrefetch(t *testing.T) {
	dir, cache := t.TempDir(), t.TempDir()
	put := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(dir, "state"), "running\n")
	put(filepath.Join(dir, "total"), "1000\n")
	put(filepath.Join(dir, "pid"), strconv.Itoa(os.Getpid()))
	put(filepath.Join(cache, "a.pkg.tar.zst"), strings.Repeat("x", 300))
	put(filepath.Join(cache, "download-x1", "b.pkg.tar.zst.part"), strings.Repeat("x", 50))
	put(filepath.Join(cache, "download-x1", "deep", "c"), strings.Repeat("x", 999)) // not counted
	p := readPrefetch(dir, cache)
	if p.State != "running" || p.Total != 1000 || p.Done != 350 {
		t.Fatalf("got %+v", p)
	}
	// running, but the process is gone
	put(filepath.Join(dir, "pid"), "999999999")
	if p := readPrefetch(dir, cache); p.State != "failed" {
		t.Fatalf("dead process: got %q", p.State)
	}
	if p := readPrefetch(filepath.Join(dir, "none"), cache); p.State != "" {
		t.Fatalf("not started: got %q", p.State)
	}
}

// Going online starts the download once and the footer shows it.
func TestPrefetchStartsWhenOnline(t *testing.T) {
	be := &fakeNet{online: true}
	be.fakePrefetch = &fakePrefetch{}
	m := New(be, false, time.Now())
	if err := m.Load(); err != nil {
		t.Fatal(err)
	}
	drive(m, m.Init())
	if be.fakePrefetch.start.IsZero() {
		t.Fatal("download not started")
	}
	_, _ = m.Update(pfMsg(be.PrefetchStatus()))
	if !strings.Contains(m.Render(80, 22), "Downloading packages:") {
		t.Fatal("no download line in the footer")
	}
}

func TestDur(t *testing.T) {
	for d, want := range map[time.Duration]string{
		400 * time.Millisecond: "0s", 42 * time.Second: "42s",
		4*time.Minute + 12*time.Second: "4m 12s", 63 * time.Minute: "1h 03m",
	} {
		if got := Dur(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}

// Finished phases show their time, and the end screen the total.
func TestRunTimes(t *testing.T) {
	m := New(NewDemo(), false, time.Now())
	m.step = stRun
	t0 := time.Now().Add(-5 * time.Minute)
	m.runAt = t0
	m.phases = []string{"Partitioning", "Installing packages"}
	m.phaseAt = []time.Time{t0, t0.Add(12 * time.Second)}
	m.done, m.doneAt = true, t0.Add(4*time.Minute+30*time.Second)
	out := m.Render(80, 22)
	for _, want := range []string{"12s", "4m 18s", "Installed in 4m 30s"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
}
