package install

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const usageText = `usage: jos install [--repo DIR] [--dry-run] [--demo] [--once]

Asks a few questions, then runs install/jos-install of the just-os repo.
Run it as root on the Arch live USB.

  --repo DIR   the just-os repo (default: next to dist/, or the current directory, or /root/just-os)
  --dry-run    after the questions print the answers the engine would get (passwords as ***), do nothing
  --demo       fake disks, Wi-Fi (password demodemo) and install, touches nothing
  --once       print the first screen and exit`

// Run starts `jos install`. It returns the process exit code.
func Run(args []string, t0 time.Time) int {
	demo := os.Getenv("JOS_DEMO") != "" || slices.Contains(args, "--demo")
	once := slices.Contains(args, "--once")
	dry := false
	repo := ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--demo", a == "--once", a == "--timing":
		case a == "--dry-run" || a == "-n":
			dry = true
		case a == "--repo" && i+1 < len(args):
			i++
			repo = args[i]
		case strings.HasPrefix(a, "--repo="):
			repo = strings.TrimPrefix(a, "--repo=")
		case a == "-h" || a == "--help":
			fmt.Fprintln(os.Stderr, usageText)
			return 0
		default:
			fmt.Fprintf(os.Stderr, "jos install: unknown argument %q\n%s\n", a, usageText)
			return 2
		}
	}

	var be Backend = NewDemo()
	if !demo {
		exe, _ := os.Executable()
		cwd, _ := os.Getwd()
		r, err := findRepo(repo, filepath.Dir(exe), cwd)
		if err != nil {
			fmt.Fprintln(os.Stderr, "jos install:", err)
			return 1
		}
		be = &Sys{Repo: r}
		if dry {
			be = dryRun{be, &fakePrefetch{}}
		}
	}
	m := New(be, dry, t0)
	if err := m.Load(); err != nil {
		fmt.Fprintln(os.Stderr, "jos install:", err)
		return 1
	}
	if once {
		fmt.Println(m.Render(80, 25))
		return 0
	}
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "jos install:", err)
		return 1
	}
	if m.dryEnv != nil {
		fmt.Println(strings.Join(m.dryEnv, "\n"))
	}
	return 0
}
