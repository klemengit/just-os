package bar

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/just-os/jos/internal/sync"
)

// The bar config may be a link into jos-home, the personal repo. It is then
// handled as `jos extras` handles its file there: pull before, offer a commit
// after, never push.

const pullLimit = 10 * time.Second

// isLayer reports whether a path of jos-home is in a layer, a checkout of its
// own that is never written to.
func isLayer(rel string) bool { return strings.HasPrefix(rel, "layers"+string(filepath.Separator)) }

// resolve follows every link of the config and the repo; rel is the config's
// path in the repo, ok false when it is not a file of it.
func (s *Sys) resolve() (repo, rel string, ok bool) {
	file, err := filepath.EvalSymlinks(s.Config)
	if err != nil {
		return "", "", false
	}
	if repo, err = filepath.EvalSymlinks(s.Repo); err != nil {
		return "", "", false
	}
	rel, err = filepath.Rel(repo, file)
	return repo, rel, err == nil && filepath.IsLocal(rel)
}

func (s *Sys) git(args ...string) (string, error) {
	repo, _, _ := s.resolve()
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// Pull updates the personal repo and returns why it did not, or "".
func (s *Sys) Pull(ctx context.Context) string {
	// git and ssh must not ask for a password on top of the screen; only for the
	// pull, so the restarted bar does not inherit it
	defer quiet("GIT_TERMINAL_PROMPT", "0")()
	if cmd, _ := s.git("config", "core.sshCommand"); cmd == "" && os.Getenv("GIT_SSH_COMMAND") == "" {
		defer quiet("GIT_SSH_COMMAND", "ssh -o BatchMode=yes")()
	}
	limit := s.PullLimit
	if limit == 0 {
		limit = pullLimit
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	var out strings.Builder
	sync.PullPersonalContext(ctx, s.Repo, &out)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Sprintf("jos-home: pull: no answer in %v", limit)
	}
	var notes []string
	for _, l := range strings.Split(out.String(), "\n") {
		if f := strings.Fields(l); len(f) > 1 && (f[0] == "skip" || f[0] == "fail") {
			notes = append(notes, strings.Join(f[1:], " "))
		}
	}
	return strings.Join(notes, "; ")
}

// quiet sets a variable and returns how to put it back.
func quiet(name, value string) func() {
	old, had := os.LookupEnv(name)
	os.Setenv(name, value)
	return func() {
		if had {
			os.Setenv(name, old)
		} else {
			os.Unsetenv(name)
		}
	}
}

// Changed reports whether git sees a change in the config.
func (s *Sys) Changed() (bool, error) {
	_, rel, _ := s.resolve()
	out, err := s.git("status", "--porcelain", "--", rel)
	if err != nil {
		return false, errors.New("git status: " + out)
	}
	return out != "", nil
}

// Commit commits the config and nothing else.
func (s *Sys) Commit(msg string) error {
	_, rel, _ := s.resolve()
	if out, err := s.git("add", "--", rel); err != nil {
		return errors.New("git add: " + out)
	}
	if out, err := s.git("commit", "-q", "-m", msg, "--", rel); err != nil {
		return errors.New("git commit: " + out)
	}
	return nil
}
