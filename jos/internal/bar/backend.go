package bar

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Files is what the tool reads. Config is nil when missing.
type Files struct {
	Config, Default         []byte
	ConfigPath, DefaultPath string
	InRepo                  bool     // the config is a file of jos-home
	Layer                   bool     // of a shared layer in it
	Seen                    []string // icons there were last time
	HaveSeen                bool     // false on the first run
}

// Backend reads the bar config and writes it.
type Backend interface {
	Load() (Files, error)
	// Save writes the user config and restarts the bar. If the bar does not
	// come up, the old file is put back. A config of a layer is not written to:
	// the new one goes into jos-home and the link there.
	Save(config []byte) error
	// Remember records the icons there are now.
	Remember(ids []string) error
	// Pull, Changed and Commit are for a config in jos-home (Files.InRepo).
	Pull(context.Context) string
	Changed() (bool, error)
	Commit(msg string) error
}

// Sys is the real system.
type Sys struct {
	Config, Default string // paths
	State           string // ~/.local/state/just-os
	Repo            string // the jos-home checkout
	Restart         func() error
	Running         func() bool
	Wait            time.Duration // between restart and check
	PullLimit       time.Duration // 0: pullLimit
}

// NewSys returns the backend for this user.
func NewSys() *Sys {
	home, _ := os.UserHomeDir()
	dir := func(env, def string) string {
		if d := os.Getenv(env); d != "" {
			return d
		}
		return filepath.Join(home, def)
	}
	return &Sys{
		Config:  filepath.Join(dir("XDG_CONFIG_HOME", ".config"), "waybar", "config.jsonc"),
		Default: "/usr/share/just-os/waybar/config.jsonc",
		State:   filepath.Join(dir("XDG_STATE_HOME", ".local/state"), "just-os"),
		Repo:    filepath.Join(home, ".local/share/jos-home"), // as jos sync
		Restart: func() error {
			if out, err := exec.Command("jos-bar").CombinedOutput(); err != nil {
				return fmt.Errorf("jos-bar: %v %s", err, bytes.TrimSpace(out))
			}
			return nil
		},
		Running: func() bool { return exec.Command("pgrep", "-x", "waybar").Run() == nil },
		Wait:    time.Second,
	}
}

func (s *Sys) seenFile() string { return filepath.Join(s.State, "bar-seen") }

// optional reads a file that may be missing (nil then).
func optional(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err == nil && b == nil {
		b = []byte{}
	}
	return b, err
}

// Load reads both config files and the seen list.
func (s *Sys) Load() (f Files, err error) {
	f.ConfigPath, f.DefaultPath = s.Config, s.Default
	if f.Default, err = os.ReadFile(s.Default); err != nil {
		return f, err
	}
	if f.Config, err = optional(s.Config); err != nil {
		return f, err
	}
	_, rel, ok := s.resolve()
	f.InRepo, f.Layer = ok, ok && isLayer(rel)
	if b, err := os.ReadFile(s.seenFile()); err == nil {
		f.Seen, f.HaveSeen = strings.Fields(string(b)), true
	}
	return f, nil
}

// Remember writes the seen list.
func (s *Sys) Remember(ids []string) error {
	if err := os.MkdirAll(s.State, 0o755); err != nil {
		return err
	}
	return writeFile(s.seenFile(), []byte(strings.Join(ids, "\n")+"\n"))
}

// target follows symlinks (a file may live in jos-home), also a dangling one.
func target(path string) string {
	for range 16 {
		t, err := os.Readlink(path)
		if err != nil {
			break
		}
		if !filepath.IsAbs(t) {
			t = filepath.Join(filepath.Dir(path), t)
		}
		path = t
	}
	return path
}

// writeFile replaces the content in one step and keeps symlinks and the mode.
func writeFile(path string, data []byte) error {
	path = target(path)
	mode := fs.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".jos-bar-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	err = errors.Join(err, tmp.Chmod(mode), tmp.Sync(), tmp.Close())
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// relink points the link at to, in one step.
func relink(link, to string) error {
	tmp := filepath.Join(filepath.Dir(link), ".jos-bar-link")
	os.Remove(tmp)
	if err := os.Symlink(to, tmp); err != nil {
		return err
	}
	defer os.Remove(tmp)
	return os.Rename(tmp, link)
}

// fromLayer returns how to save a config that is linked from a layer: a new
// file of jos-home, linked as `jos sync` does, which wins over the layer.
func (s *Sys) fromLayer() (write func([]byte) error, restore func() error, err error) {
	layer, err := os.Readlink(s.Config)
	if err != nil {
		return nil, nil, fmt.Errorf("%s comes from a layer through a linked folder: not saved", s.Config)
	}
	own := filepath.Join(s.Repo, "home", ".config", "waybar", "config.jsonc")
	if _, err := os.Lstat(own); !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("jos-home already has %s, not linked: not saved. Run jos sync to use it, or remove it.", own)
	}
	write = func(config []byte) error {
		if err := writeFile(own, config); err != nil {
			return err
		}
		return relink(s.Config, own)
	}
	restore = func() error {
		err := relink(s.Config, layer)
		if err == nil {
			if err = os.Remove(own); errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
		}
		return err
	}
	return write, restore, nil
}

// Save backs up, writes, restarts the bar and checks it.
func (s *Sys) Save(config []byte) error {
	old, err := optional(s.Config)
	if err != nil {
		return err
	}
	backup := filepath.Join(s.State, "bar-backup", filepath.Base(s.Config))
	if old != nil {
		if err := writeFile(backup, old); err != nil {
			return fmt.Errorf("backup: %w", err)
		}
	}
	restore := func() error {
		if old != nil {
			return writeFile(s.Config, old)
		}
		if err := os.Remove(target(s.Config)); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	write := func(config []byte) error { return writeFile(s.Config, config) }
	if _, rel, ok := s.resolve(); ok && isLayer(rel) {
		if write, restore, err = s.fromLayer(); err != nil {
			return err
		}
	}
	if err := write(config); err != nil {
		return errors.Join(err, restore())
	}
	err = s.Restart()
	if err == nil {
		time.Sleep(s.Wait)
		if s.Running() {
			return nil
		}
		err = errors.New("waybar stopped")
	}
	if rerr := restore(); rerr != nil {
		return fmt.Errorf("bar did not start (%v) and restoring failed: %v; copy in %s", err, rerr, backup)
	}
	if rerr := s.Restart(); rerr != nil {
		return fmt.Errorf("bar did not start (%v); old file restored, but: %v", err, rerr)
	}
	return fmt.Errorf("bar did not start (%v); old file restored", err)
}
