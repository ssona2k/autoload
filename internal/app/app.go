// Package app orchestrates one bootstrap: detect the control node, install
// Ansible if needed, apply the playbook, then apply it again and require
// changed=0. Progress is reported as messages so any UI can render it.
package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"time"

	"autoload/internal/bootstrap"
	"autoload/internal/runner"
)

// ErrNotIdempotent means the second run still changed something.
var ErrNotIdempotent = errors.New("second run reported changes: playbook is not idempotent")

type Options struct {
	Playbook  fs.FS    // embedded playbook, used when Dir is empty
	Dir       string   // on-disk ansible directory (overrides Playbook)
	Inventory string   // inventory override; default is the playbook's own
	Once      bool     // skip the idempotency run
	Keep      bool     // keep the extracted playbook directory
	ExtraArgs []string // passed through to ansible-playbook
}

// Messages, in the order they are emitted.
type (
	PlatformMsg     struct{ Platform bootstrap.Platform }
	InstallStartMsg struct{ Method string }
	InstallLineMsg  struct{ Line string }
	InstallDoneMsg  struct {
		Took time.Duration
		Err  error
	}
	AnsibleMsg struct {
		Version   string
		Installed bool // installed by this run
	}
	WorkdirMsg struct {
		Dir      string
		Embedded bool
	}
	RunStartMsg struct {
		N     int
		Title string
	}
	RunLineMsg struct {
		N    int
		Line string
	}
	RunEventMsg struct {
		N     int
		Event runner.Event
	}
	RunDoneMsg struct {
		N   int
		Err error
	}
	DoneMsg struct{ Result Result }
)

type Result struct {
	Err        error
	Once       bool
	Idempotent bool
	Changed    []string // tasks the verification run changed
	Notes      []string // messages from successful tasks (e.g. the dashboard URL)
}

// Run does the whole bootstrap. emit is called synchronously from this
// goroutine; the final message is always DoneMsg.
func Run(ctx context.Context, o Options, emit func(any)) (res Result) {
	res.Once = o.Once
	defer func() { emit(DoneMsg{Result: res}) }()

	p := bootstrap.Detect()
	emit(PlatformMsg{Platform: p})

	version, err := bootstrap.AnsibleVersion(ctx)
	installed := false
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			if res.Err = install(ctx, p, emit); res.Err != nil {
				return
			}
			version, err = bootstrap.AnsibleVersion(ctx)
			installed = true
		}
		if err != nil {
			res.Err = fmt.Errorf("ansible-playbook unusable: %w", err)
			return
		}
	}
	emit(AnsibleMsg{Version: version, Installed: installed})

	dir := o.Dir
	if dir == "" {
		d, cleanup, err := bootstrap.Extract(o.Playbook)
		if err != nil {
			res.Err = fmt.Errorf("unpacking playbook: %w", err)
			return
		}
		if !o.Keep {
			defer cleanup()
		}
		dir = d
	}
	emit(WorkdirMsg{Dir: dir, Embedded: o.Dir == ""})

	first, err := play(ctx, 1, "apply", dir, o, emit)
	res.Notes = notes(first)
	if err != nil {
		res.Err = err
		return
	}
	if o.Once {
		return
	}

	second, err := play(ctx, 2, "verify idempotency", dir, o, emit)
	if n := notes(second); len(n) > 0 {
		res.Notes = n
	}
	if err != nil {
		res.Err = err
		return
	}
	for _, t := range second.Filter(runner.Changed) {
		res.Changed = append(res.Changed, taskLabel(t))
	}
	res.Idempotent = second.Idempotent()
	if !res.Idempotent {
		res.Err = ErrNotIdempotent
	}
	return
}

func install(ctx context.Context, p bootstrap.Platform, emit func(any)) error {
	cmds, method, err := bootstrap.InstallCommands(p)
	if err != nil {
		return err
	}
	emit(InstallStartMsg{Method: method})
	start := time.Now()
	for _, c := range cmds {
		if err = runner.Stream(ctx, c, func(l string) { emit(InstallLineMsg{Line: l}) }); err != nil {
			err = fmt.Errorf("installing Ansible (%s): %w", c, err)
			break
		}
	}
	emit(InstallDoneMsg{Took: time.Since(start), Err: err})
	return err
}

func play(ctx context.Context, n int, title, dir string, o Options, emit func(any)) (*runner.State, error) {
	emit(RunStartMsg{N: n, Title: title})
	st := runner.NewState()
	var parser runner.Parser
	err := runner.Stream(ctx, runner.PlaybookCommand(dir, o.Inventory, o.ExtraArgs), func(line string) {
		emit(RunLineMsg{N: n, Line: line})
		for _, ev := range parser.Parse(line) {
			st.Apply(ev)
			emit(RunEventMsg{N: n, Event: ev})
		}
	})
	switch {
	case err != nil:
		err = fmt.Errorf("run %d: ansible-playbook failed: %w", n, err)
	case len(st.Recaps) == 0:
		err = fmt.Errorf("run %d: no PLAY RECAP in ansible-playbook output", n)
	case st.Failed():
		err = fmt.Errorf("run %d: a host failed or was unreachable", n)
	}
	emit(RunDoneMsg{N: n, Err: err})
	return st, err
}

func notes(st *runner.State) []string {
	if st == nil {
		return nil
	}
	var out []string
	for _, t := range st.Tasks {
		if t.Status != runner.Failed {
			out = append(out, t.Msgs...)
		}
	}
	return out
}

func taskLabel(t *runner.Task) string {
	if t.Role == "" {
		return t.Name
	}
	return t.Role + " : " + t.Name
}
