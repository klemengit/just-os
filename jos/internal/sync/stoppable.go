package sync

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// PullPersonalContext is PullPersonal for a caller that can stop it: ending ctx
// stops the fetch. The fast-forward after it is never killed, so a stopped pull
// leaves the checkout as it was.
func PullPersonalContext(ctx context.Context, data string, out io.Writer) {
	s := &Syncer{Data: data, Out: out, Now: time.Now, ctx: ctx}
	s.pull("jos-home", data)
}

// fastForward updates a checkout from its upstream.
func (s *Syncer) fastForward(dir string) error {
	if s.ctx == nil {
		_, err := git(dir, "pull", "--ff-only", "--quiet")
		return err
	}
	if err := fetch(s.ctx, dir); err != nil {
		return err
	}
	_, err := git(dir, "merge", "--ff-only", "--quiet", "@{upstream}")
	return err
}

// fetch runs git fetch in a process group of its own and, when ctx ends, stops
// all of it, ssh included.
func fetch(ctx context.Context, dir string) error {
	cmd := exec.CommandContext(ctx, "git", "fetch", "--quiet")
	cmd.Dir = dir
	var errb bytes.Buffer
	cmd.Stderr = &errb
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// TERM first, so git removes its lock files
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		if cmd.Process != nil {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) // whatever is left
		}
		return ctx.Err()
	}
	if msg := strings.TrimSpace(errb.String()); err != nil && msg != "" {
		return errors.New(firstLine(msg))
	}
	return err
}
