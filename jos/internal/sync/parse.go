package sync

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// RepoLine is one line of a `repos` file.
type RepoLine struct {
	URL    string
	Target string // as written, e.g. ~/.config/nvim; empty for a layer
	Layer  bool
}

// Name is the short name of the repo: the last URL element without ".git".
func (r RepoLine) Name() string {
	u := strings.TrimRight(r.URL, "/")
	u = strings.TrimSuffix(u, ".git")
	if i := strings.LastIndexAny(u, "/:"); i >= 0 {
		u = u[i+1:]
	}
	return u
}

// ParseRepos reads the text of a `repos` file: "URL  target" or "URL  (layer)",
// blank lines and # comments ignored.
func ParseRepos(text string) ([]RepoLine, error) {
	var out []RepoLine
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 2 {
			return nil, fmt.Errorf("repos line %d: want \"URL  target\" or \"URL  (layer)\", got %q", i+1, line)
		}
		r := RepoLine{URL: f[0]}
		if f[1] == "(layer)" {
			r.Layer = true
		} else {
			r.Target = f[1]
		}
		out = append(out, r)
	}
	return out, nil
}

// ParsePackages reads a `packages` file: one name per line, # comments.
func ParsePackages(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		out = append(out, strings.Fields(line)...)
	}
	return out
}

// ExpandHome turns "~" and "~/x" into a path under home.
func ExpandHome(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

// SameRemote compares two remote URLs, ignoring a trailing slash or ".git".
func SameRemote(a, b string) bool {
	norm := func(s string) string {
		s = strings.TrimRight(strings.TrimSpace(s), "/")
		return strings.TrimSuffix(s, ".git")
	}
	return norm(a) == norm(b)
}

func readOpt(path string) (string, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	return string(b), err
}
