package update

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/just-os/jos/internal/style"
)

const (
	aurRPC  = "https://aur.archlinux.org/rpc/v5/info"
	minAge  = 3 * 24 * time.Hour // newer AUR changes are held back
	rpcBulk = 100                // package names per RPC request
)

// pending is one line of `yay -Qua`.
type pending struct{ Name, Old, New string }

// aurInfo is what the AUR RPC says about one package. Maintainer is "" when orphaned.
type aurInfo struct {
	Name         string
	Version      string
	Maintainer   string
	LastModified int64
}

// parsePending reads `yay -Qua` output ("name old -> new"); ignored packages are dropped.
func parsePending(out string) []pending {
	var ps []pending
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[2] != "->" || f[len(f)-1] == "[ignored]" {
			continue
		}
		ps = append(ps, pending{f[0], f[1], f[3]})
	}
	return ps
}

// parseInfo reads the RPC answer, keyed by package name.
func parseInfo(b []byte) (map[string]aurInfo, error) {
	var r struct {
		Error   string
		Results []struct {
			Name         string
			Version      string
			Maintainer   *string
			LastModified int64
		}
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if r.Error != "" {
		return nil, fmt.Errorf("AUR: %s", r.Error)
	}
	m := map[string]aurInfo{}
	for _, x := range r.Results {
		in := aurInfo{x.Name, x.Version, "", x.LastModified}
		if x.Maintainer != nil {
			in.Maintainer = *x.Maintainer
		}
		m[x.Name] = in
	}
	return m, nil
}

// fetchInfo asks the AUR RPC (at base) about names.
func fetchInfo(base string, names []string) (map[string]aurInfo, error) {
	c := http.Client{Timeout: 10 * time.Second}
	all := map[string]aurInfo{}
	for chunk := range slices.Chunk(names, rpcBulk) {
		q := url.Values{"arg[]": chunk}
		resp, err := c.Get(base + "?" + q.Encode())
		if err != nil {
			var ue *url.Error
			if errors.As(err, &ue) {
				err = ue.Err // without the long address
			}
			return nil, err
		}
		var buf bytes.Buffer
		_, err = buf.ReadFrom(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			return nil, &httpError{resp.Status}
		}
		m, err := parseInfo(buf.Bytes())
		if err != nil {
			return nil, err
		}
		for k, v := range m {
			all[k] = v
		}
	}
	return all, nil
}

// holdReasons says why a pending update should wait; empty means go ahead.
// stored maps package to the maintainer seen before ("" = orphaned).
func holdReasons(name string, info map[string]aurInfo, stored map[string]string, now time.Time) []string {
	in, ok := info[name]
	if !ok {
		return []string{"no longer in the AUR"}
	}
	var rs []string
	if age := now.Sub(time.Unix(in.LastModified, 0)); age < minAge {
		rs = append(rs, "changed "+ageText(age))
	}
	if old, ok := stored[name]; ok && old != in.Maintainer {
		rs = append(rs, "maintainer changed: "+orNone(old)+" → "+orNone(in.Maintainer))
	}
	return rs
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

func ageText(d time.Duration) string {
	switch {
	case d < time.Hour:
		return "less than an hour ago"
	case d < 2*time.Hour:
		return "1 hour ago"
	case d < 24*time.Hour:
		return fmt.Sprintf("%d hours ago", int(d.Hours()))
	}
	n := int(d.Hours() / 24)
	if n == 1 {
		return "1 day ago"
	}
	return fmt.Sprintf("%d days ago", n)
}

// withBaseline records the maintainer of every package that has none stored yet.
// It returns a new map and whether it differs; stored values are never changed.
func withBaseline(stored map[string]string, info map[string]aurInfo) (map[string]string, bool) {
	out := map[string]string{}
	for k, v := range stored {
		out[k] = v
	}
	changed := false
	for n, in := range info {
		if _, ok := out[n]; !ok {
			out[n] = in.Maintainer
			changed = true
		}
	}
	return out, changed
}

// withApproved sets the stored maintainer of the packages that were installed.
func withApproved(stored map[string]string, info map[string]aurInfo, names []string) map[string]string {
	out := map[string]string{}
	for k, v := range stored {
		out[k] = v
	}
	for _, n := range names {
		if in, ok := info[n]; ok {
			out[n] = in.Maintainer
		}
	}
	return out
}

// yayArgs is the update command; held packages go to --ignore.
func yayArgs(held []string) []string {
	args := []string{"-Sua"}
	if len(held) > 0 {
		args = append(args, "--ignore", strings.Join(held, ","))
	}
	return args
}

func maintainersFile() string {
	return filepath.Join(filepath.Dir(seenFile()), "aur-maintainers.json")
}

func loadMaintainers() map[string]string {
	m := map[string]string{}
	if b, err := os.ReadFile(maintainersFile()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func saveMaintainers(m map[string]string) error {
	f := maintainersFile()
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return os.WriteFile(f, append(b, '\n'), 0o644)
}

// askNo is like ask, but plain Enter means no.
func askNo(q string) bool {
	fmt.Print(style.Text(q+" [y/N] ", style.Fg, nil, true))
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "y" || a == "yes"
}

// pendingAUR lists pending AUR updates. yay exits non-zero with no output when there are none.
func pendingAUR() ([]pending, error) {
	var out, errb bytes.Buffer
	cmd := exec.Command("yay", "-Qua")
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil && (out.Len() > 0 || errb.Len() > 0) {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(errb.String()))
	}
	return parsePending(out.String()), nil
}

// updateAUR updates the AUR packages, holding back risky ones (see holdReasons).
func updateAUR(dry bool) {
	ps, err := pendingAUR()
	if err != nil {
		say("", style.Yellow, "Could not list AUR updates: "+err.Error())
		return
	}
	var names []string
	if out, err := exec.Command("pacman", "-Qmq").Output(); err == nil {
		names = strings.Fields(string(out))
	}
	for _, p := range ps {
		if !slices.Contains(names, p.Name) {
			names = append(names, p.Name)
		}
	}
	info, err := fetchInfo(aurRPC, names)
	if len(ps) == 0 {
		if err == nil && !dry { // remember the maintainers, to notice a later change
			if base, changed := withBaseline(loadMaintainers(), info); changed {
				_ = saveMaintainers(base)
			}
		}
		say("", style.Green, "No AUR updates.")
		return
	}
	if err != nil {
		say("", style.Yellow, "AUR check failed ("+err.Error()+"), so risky updates cannot be held back.")
		if dry {
			run(dry, "yay", yayArgs(nil)...)
			return
		}
		if askNo("Update AUR packages without the check?") {
			if err := run(dry, "yay", yayArgs(nil)...); err != nil {
				say("", style.Yellow, "AUR update failed: "+err.Error())
			}
		}
		return
	}

	stored := loadMaintainers()
	now := time.Now()
	var held []string
	var lines []string
	for _, p := range ps {
		if rs := holdReasons(p.Name, info, stored, now); len(rs) > 0 {
			held = append(held, p.Name)
			lines = append(lines, fmt.Sprintf("  %s  %s -> %s  %s", p.Name, p.Old, p.New, muted(strings.Join(rs, "; "))))
		}
	}
	if base, changed := withBaseline(stored, info); changed && !dry {
		_ = saveMaintainers(base)
		stored = base
	}
	if len(held) > 0 {
		say("", style.Yellow, "Held back (new or changed in the AUR):")
		fmt.Println(strings.Join(lines, "\n"))
		if !dry && askNo("Install these anyway?") {
			held = nil
		}
	}
	if len(held) == len(ps) {
		fmt.Println(muted("All pending AUR updates are held back."))
		return
	}
	if err := run(dry, "yay", yayArgs(held)...); err != nil {
		say("", style.Yellow, "AUR update failed: "+err.Error())
		return
	}
	if !dry {
		var done []string
		for _, p := range ps {
			if slices.Contains(held, p.Name) {
				continue
			}
			// yay also succeeds when an update is skipped in its own menu
			out, _ := exec.Command("pacman", "-Q", p.Name).Output()
			if strings.TrimSpace(string(out)) == p.Name+" "+p.New {
				done = append(done, p.Name)
			}
		}
		_ = saveMaintainers(withApproved(stored, info, done))
	}
}
