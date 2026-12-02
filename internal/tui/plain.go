package tui

import (
	"context"
	"errors"
	"fmt"
	"io"

	"autoload/internal/app"
)

// RunPlain prints raw Ansible output with short headers. Used with --plain
// and whenever stdout is not a terminal.
func RunPlain(ctx context.Context, o app.Options, w io.Writer) app.Result {
	return app.Run(ctx, o, func(msg any) {
		switch m := msg.(type) {
		case app.PlatformMsg:
			fmt.Fprintf(w, "==> Control node: %s\n", m.Platform)
		case app.InstallStartMsg:
			fmt.Fprintf(w, "==> ansible-playbook not found, installing Ansible via %s\n", m.Method)
		case app.InstallLineMsg:
			fmt.Fprintln(w, m.Line)
		case app.AnsibleMsg:
			fmt.Fprintf(w, "==> %s\n", m.Version)
		case app.WorkdirMsg:
			src := "--dir"
			if m.Embedded {
				src = "embedded"
			}
			fmt.Fprintf(w, "==> Playbook (%s): %s\n", src, m.Dir)
		case app.RunStartMsg:
			fmt.Fprintf(w, "\n==> Run %d: %s\n", m.N, m.Title)
		case app.RunLineMsg:
			fmt.Fprintln(w, m.Line)
		case app.DoneMsg:
			printVerdict(w, m.Result)
		}
	})
}

func printVerdict(w io.Writer, r app.Result) {
	fmt.Fprintln(w)
	for _, n := range r.Notes {
		fmt.Fprintf(w, "==> %s\n", n)
	}
	switch {
	case r.Err == nil && r.Once:
		fmt.Fprintln(w, "==> APPLIED ✓ (idempotency check skipped)")
	case r.Err == nil:
		fmt.Fprintln(w, "==> IDEMPOTENT ✓  second run: changed=0")
	case errors.Is(r.Err, app.ErrNotIdempotent):
		fmt.Fprintln(w, "==> NOT IDEMPOTENT ✗  second run changed:")
		for _, t := range r.Changed {
			fmt.Fprintf(w, "    - %s\n", t)
		}
	default:
		fmt.Fprintf(w, "==> FAILED ✗  %v\n", r.Err)
	}
}
