package install

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The package download during the questions: install/jos-prefetch downloads
// what jos-install needs into the live system's package cache as soon as the
// network screen is passed; jos-install waits for it and uses the packages.
// The wizard only starts it and shows how far it is.

// Prefetch is the state of the package download.
type Prefetch struct {
	State       string // "" (not started), running, done, failed or skipped
	Done, Total int64  // bytes; Total is 0 until the packages are worked out
}

// Line is the footer line of the wizard: how far the download is, or "" when
// there is nothing to show (not started, failed, skipped: jos-install then
// downloads as before).
func (p Prefetch) Line() string {
	mb := func(n int64) int64 { return n / 1e6 }
	switch {
	case p.State == "running" && p.Total > 0:
		return fmt.Sprintf("Downloading packages: %d/%d MB", mb(min(p.Done, p.Total)), mb(p.Total))
	case p.State == "done" && p.Total > 0:
		return fmt.Sprintf("Packages downloaded (%d MB)", mb(p.Total))
	}
	return ""
}

// prefetchEvery is how often the wizard reads the download state.
var prefetchEvery = time.Second

const (
	prefetchDir   = "/run/jos-prefetch"
	prefetchCache = "/var/cache/pacman/pkg"
)

// Prefetch starts install/jos-prefetch in its own session, so it goes on when
// the wizard is left. It does nothing when it already runs or is done.
func (s *Sys) Prefetch() {
	cmd := exec.Command("bash", filepath.Join(s.Repo, "install", "jos-prefetch"))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if cmd.Start() == nil {
		go cmd.Wait()
	}
}

func (s *Sys) PrefetchStatus() Prefetch { return readPrefetch(prefetchDir, prefetchCache) }

// readPrefetch reads the state files of jos-prefetch in dir and adds up the
// sizes of the files in the package cache (also the partial downloads in its
// download-* folders). A "running" state whose process is gone is "failed".
func readPrefetch(dir, cache string) Prefetch {
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name))
		return strings.TrimSpace(string(b))
	}
	p := Prefetch{State: read("state")}
	p.Total, _ = strconv.ParseInt(read("total"), 10, 64)
	if p.State == "running" {
		pid, err := strconv.Atoi(read("pid"))
		if err != nil || syscall.Kill(pid, 0) == syscall.ESRCH {
			p.State = "failed"
		}
	}
	_ = filepath.WalkDir(cache, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && path != cache && strings.Count(strings.TrimPrefix(path, cache), "/") > 1 {
			return filepath.SkipDir
		}
		if d.Type().IsRegular() {
			if info, err := d.Info(); err == nil {
				p.Done += info.Size()
			}
		}
		return nil
	})
	return p
}

// fakePrefetch is the download for --demo and --dry-run: 690 MB at 40 MB/s,
// touching nothing.
type fakePrefetch struct {
	mu    sync.Mutex
	start time.Time
}

const fakeTotal = 690e6

func (f *fakePrefetch) Prefetch() {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.start.IsZero() {
		f.start = time.Now()
	}
}

func (f *fakePrefetch) PrefetchStatus() Prefetch {
	if f == nil {
		return Prefetch{}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.start.IsZero() {
		return Prefetch{}
	}
	done := int64(time.Since(f.start).Seconds() * 40e6)
	if done >= fakeTotal {
		return Prefetch{State: "done", Done: fakeTotal, Total: fakeTotal}
	}
	return Prefetch{State: "running", Done: done, Total: fakeTotal}
}

// dryRun is the real backend with a fake download, for --dry-run.
type dryRun struct {
	Backend
	pf *fakePrefetch
}

func (d dryRun) Prefetch()                { d.pf.Prefetch() }
func (d dryRun) PrefetchStatus() Prefetch { return d.pf.PrefetchStatus() }
