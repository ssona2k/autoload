// Command bootstrap turns an empty Debian machine into a dashboard server.
//
// It carries the Ansible playbook inside the binary: copy it to the machine
// and run it. Go only orchestrates (install Ansible, run the playbook twice,
// show progress); every configuration value lives in ansible/group_vars.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"golang.org/x/term"

	"autoload"
	"autoload/internal/app"
	"autoload/internal/bootstrap"
	"autoload/internal/tui"
)

func main() {
	os.Exit(run())
}

func run() int {
	var (
		o       app.Options
		plain   bool
		extract string
	)
	flag.BoolVar(&plain, "plain", false, "print raw Ansible output instead of the TUI")
	flag.BoolVar(&o.Once, "once", false, "apply once and skip the idempotency run")
	flag.StringVar(&o.Dir, "dir", "", "use an on-disk `ansible` directory instead of the embedded playbook")
	flag.StringVar(&o.Inventory, "i", "", "inventory `file` (default: the playbook's inventory.ini)")
	flag.BoolVar(&o.Keep, "keep", false, "keep the extracted playbook directory after the run")
	flag.StringVar(&extract, "extract", "", "write the embedded playbook to `dir` and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, `Usage: %s [flags] [-- ansible-playbook args]

Turns this Debian machine into a dashboard server with Ansible, then runs the
playbook a second time and checks that nothing changed (idempotency).

Flags:
`, filepath.Base(os.Args[0]))
		flag.PrintDefaults()
		fmt.Fprint(os.Stderr, `
Examples:
  bootstrap                             apply + verify (asks for sudo)
  bootstrap -- -e dashboard_title=Demo  override one variable for this run
  bootstrap --extract ./ansible         get the playbook to edit, then: bootstrap --dir ./ansible

Exit codes: 0 ok, 1 failed, 2 not idempotent, 130 aborted
`)
	}
	flag.Parse()
	o.ExtraArgs = flag.Args()
	o.Playbook = autoload.Playbook()

	if extract != "" {
		if err := bootstrap.ExtractTo(o.Playbook, extract); err != nil {
			fmt.Fprintln(os.Stderr, "extract:", err)
			return 1
		}
		fmt.Printf("Playbook written to %s\nEdit it, then run: %s --dir %s\n", extract, filepath.Base(os.Args[0]), extract)
		return 0
	}

	for _, p := range []*string{&o.Dir, &o.Inventory} {
		if *p != "" {
			abs, err := filepath.Abs(*p)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			*p = abs
		}
	}
	if o.Dir != "" {
		if _, err := os.Stat(filepath.Join(o.Dir, "site.yml")); err != nil {
			fmt.Fprintf(os.Stderr, "--dir %s: no site.yml there\n", o.Dir)
			return 1
		}
	}

	if err := bootstrap.ReexecAsRoot(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var res app.Result
	if plain || !term.IsTerminal(int(os.Stdout.Fd())) {
		res = tui.RunPlain(ctx, o, os.Stdout)
	} else {
		res = tui.Run(ctx, o)
	}

	switch {
	case res.Err == nil:
		return 0
	case errors.Is(res.Err, app.ErrNotIdempotent):
		return 2
	case ctx.Err() != nil || errors.Is(res.Err, context.Canceled):
		return 130
	default:
		return 1
	}
}
