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
	Depends      []string
	MakeDepends  []string
	CheckDepends []string
}

// deps lists everything needed to build and run the package.
func (in aurInfo) deps() []string { return slices.Concat(in.Depends, in.MakeDepends, in.CheckDepends) }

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
		Results []aurInfo // a null Maintainer stays ""
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	if r.Error != "" {
		return nil, fmt.Errorf("AUR: %s", r.Error)
	}
	m := map[string]aurInfo{}
	for _, in := range r.Results {
		m[in.Name] = in
	}
	return m, nil
}

// getInfo reads one RPC answer.
func getInfo(addr string) (map[string]aurInfo, error) {
	c := http.Client{Timeout: 10 * time.Second}
	resp, err := c.Get(addr)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // without the long address
		}
		return nil, err
	}
	defer resp.Body.Close()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &httpError{resp.Status}
	}
	return parseInfo(buf.Bytes())
}

// fetchInfo asks the AUR RPC (at base) about names.
func fetchInfo(base string, names []string) (map[string]aurInfo, error) {
	all := map[string]aurInfo{}
	for chunk := range slices.Chunk(names, rpcBulk) {
		m, err := getInfo(base + "?" + url.Values{"arg[]": chunk}.Encode())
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
		return []string{"not in the AUR (any more)"}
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

// askNo is like ask, but plain Enter means no, and so does a missing terminal.
func askNo(q string) bool {
	if !stdinIsTerminal() {
		return false
	}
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
func (c checker) updateAUR(dry bool) {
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
	if dry {
		c.ask = func(string) bool { return false }
	}
	info, err := c.info(names)
	if err == nil && !dry { // remember the maintainers, to notice a later change
		if base, changed := withBaseline(loadMaintainers(), info); changed {
			_ = saveMaintainers(base)
		}
	}
	if len(ps) == 0 {
		say("", style.Green, "No AUR updates.")
		return
	}
	var pend []string
	versions := map[string]string{}
	for _, p := range ps {
		pend = append(pend, p.Name)
		versions[p.Name] = p.Old + " -> " + p.New + "  "
	}
	var ok []string
	var held []Held
	l := &lookup{}
	if err == nil {
		ok, held, l, err = c.vet(pend, versions, "Update %s anyway?")
	}
	if err != nil {
		say("", style.Yellow, "AUR check failed ("+err.Error()+"), so risky updates cannot be held back.")
		if !dry && !c.ask("Update AUR packages without the check?") {
			return
		}
		ok, l = pend, &lookup{}
	}
	if len(ok) == 0 {
		fmt.Println(muted("All pending AUR updates are held back."))
		return
	}
	// by name, so nothing else that became pending meanwhile comes along
	if err := run(dry, "yay", append([]string{"-S"}, aurTargets(ok)...)...); err != nil {
		say("", style.Yellow, "AUR update failed: "+err.Error())
	}
	if !dry {
		recordInstalled(l.info, held)
	}
}
