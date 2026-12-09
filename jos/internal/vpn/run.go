package vpn

import "os"

// Internal runs the entry points that the TUI starts by itself
// (`jos vpn _run ...`, `jos vpn _askpass`). ok is false for any other args.
func Internal(args []string) (code int, ok bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch args[0] {
	case "_run":
		return runRunner(args[1:]), true
	case "_askpass":
		return askpass(), true
	}
	return 0, false
}

// DemoRequested reports whether the demo backend was asked for.
func DemoRequested(args []string) bool {
	if os.Getenv("JOS_DEMO") != "" {
		return true
	}
	for _, a := range args {
		if a == "--demo" {
			return true
		}
	}
	return false
}
