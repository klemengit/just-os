package sync

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Protected are the top-level stub files that just-os owns; a personal repo
// must not replace them (paths relative to ~).
var Protected = map[string]bool{
	".bashrc":                     true,
	".bash_profile":               true,
	".config/hypr/hyprland.lua":   true,
	".config/hypr/hypridle.conf":  true,
	".config/hypr/hyprlock.conf":  true,
	".config/waybar/config.jsonc": true,
	".config/waybar/style.css":    true,
	".config/fuzzel/fuzzel.ini":   true,
}

// HomeFile is one file of a repo's home/ and where it goes in ~.
type HomeFile struct {
	Rel string // path relative to ~
	Src string // absolute path in the repo
}

// ListHome returns every file (not directory) below dir/home, sorted.
func ListHome(dir string) ([]HomeFile, error) {
	root := filepath.Join(dir, "home")
	var out []HomeFile
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && p == root {
				return fs.SkipAll
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		out = append(out, HomeFile{Rel: rel, Src: p})
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	return out, err
}

// MergeHome combines lists in order; a later list wins for the same Rel.
func MergeHome(lists ...[]HomeFile) []HomeFile {
	m := map[string]HomeFile{}
	for _, l := range lists {
		for _, f := range l {
			m[f.Rel] = f
		}
	}
	out := make([]HomeFile, 0, len(m))
	for _, f := range m {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	return out
}

// Link result words.
const (
	LinkOK     = "ok"
	LinkNew    = "link"
	LinkRelink = "relink"
	LinkBackup = "backup"
	LinkSkip   = "skip"
	LinkFail   = "fail"
)

// LinkFile makes home/rel a symlink to src. ours is the directory whose
// symlinks may be replaced without a backup (the jos-home checkout). It returns
// the result word and a detail text. With dry it changes nothing.
func LinkFile(home, rel, src, ours string, dry bool, bakSuffix string) (string, string) {
	if Protected[rel] {
		return LinkSkip, "stub file owned by just-os"
	}
	dst := filepath.Join(home, rel)
	fi, err := os.Lstat(dst)
	result, detail := LinkNew, ""
	switch {
	case err != nil && os.IsNotExist(err):
	case err != nil:
		return LinkFail, err.Error()
	case fi.Mode()&os.ModeSymlink != 0:
		cur, _ := os.Readlink(dst)
		if cur == src {
			return LinkOK, ""
		}
		if strings.HasPrefix(cur, ours+string(filepath.Separator)) {
			result = LinkRelink
			if !dry {
				if err := os.Remove(dst); err != nil {
					return LinkFail, err.Error()
				}
			}
		} else {
			result, detail = LinkBackup, backupPath(dst, bakSuffix)
		}
	case fi.IsDir():
		return LinkFail, "is a directory"
	default:
		result, detail = LinkBackup, backupPath(dst, bakSuffix)
	}
	if dry {
		return result, detail
	}
	if result == LinkBackup {
		if err := os.Rename(dst, detail); err != nil {
			return LinkFail, err.Error()
		}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return LinkFail, err.Error()
	}
	if err := os.Symlink(src, dst); err != nil {
		return LinkFail, err.Error()
	}
	return result, detail
}

// backupPath returns a free "<path>.jos-bak-<suffix>" name.
func backupPath(p, suffix string) string {
	b := p + ".jos-bak-" + suffix
	for i := 1; ; i++ {
		if _, err := os.Lstat(b); os.IsNotExist(err) {
			return b
		}
		b = fmt.Sprintf("%s.jos-bak-%s.%d", p, suffix, i)
	}
}
