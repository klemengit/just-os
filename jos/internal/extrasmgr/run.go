package extrasmgr

import (
	"bufio"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const usageText = `usage: jos extras [list | add NAME... | remove NAME...]

no argument   window: space marks a change, Enter applies
list          every extra with its status
add NAME      add it to the extras file of your personal repo, then run jos sync
remove NAME   uninstall it: run its uninstall scripts, remove the packages it
              brought, take it out of the extras file

flags: --dry-run  show what would happen   --yes  do not ask
       --commit / --no-commit  commit the extras file in your personal repo, or not
       --demo  fake backend   --once  print one frame`

// Run starts `jos extras`. It returns the process exit code.
func Run(args []string, t0 time.Time) int {
	demo := os.Getenv("JOS_DEMO") != "" || slices.Contains(args, "--demo")
	once := slices.Contains(args, "--once")

	m := NewSys()
	var rest []string
	var mark []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; a {
		case "--demo", "--once", "--timing":
		case "--dry-run", "-n":
			m.DryRun = true
		case "--yes", "-y":
			m.Yes = true
		case "--commit":
			m.Commit = "yes"
		case "--no-commit":
			m.Commit = "no"
		case "--pause":
			m.Pause = true
		case "--mark": // for --once: mark these extras before drawing
			if i+1 < len(args) {
				i++
				mark = strings.Split(args[i], ",")
			}
		case "-h", "--help":
			fmt.Fprintln(os.Stderr, usageText)
			return 0
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintf(os.Stderr, "jos extras: unknown flag %q\n", a)
				return 2
			}
			rest = append(rest, a)
		}
	}
	m.In = bufio.NewReader(os.Stdin)

	var be Backend = m
	if demo {
		be = NewDemo()
	}

	switch {
	case len(rest) == 0:
	case rest[0] == "list":
		list, _ := be.Extras()
		for _, e := range list {
			st := e.Status.String()
			if e.Status == Layer {
				st += ":" + e.Layer
			}
			fmt.Printf("%-12s %-10s %s\n", e.Name, st, e.Desc)
		}
		return 0
	case (rest[0] == "add" || rest[0] == "remove") && len(rest) > 1:
		if demo {
			fmt.Fprintln(os.Stderr, "jos extras: --demo only works with the window")
			return 2
		}
		if rest[0] == "add" {
			return m.Apply(rest[1:], nil)
		}
		return m.Apply(nil, rest[1:])
	case rest[0] == "_apply": // the window runs this in the terminal
		var add, rem []string
		for _, a := range rest[1:] {
			switch {
			case strings.HasPrefix(a, "add:"):
				add = append(add, a[4:])
			case strings.HasPrefix(a, "remove:"):
				rem = append(rem, a[7:])
			}
		}
		return m.Apply(add, rem)
	default:
		fmt.Fprintln(os.Stderr, usageText)
		return 2
	}

	list, err := be.Extras()
	if err != nil {
		fmt.Fprintln(os.Stderr, "jos extras:", err)
		return 1
	}
	md := New(be, list, t0)
	for _, n := range mark {
		md.mark(n)
	}
	if once {
		if len(mark) > 0 {
			md.askConfirm()
		}
		fmt.Println(md.Render(72, 22))
		return 0
	}
	if _, err := tea.NewProgram(md).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "jos extras:", err)
		return 1
	}
	return 0
}
