package runner

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Command is an external program to run with streamed output.
type Command struct {
	Name string
	Args []string
	Dir  string
	Env  []string // added on top of the current environment
}

func (c Command) String() string { return strings.Join(append([]string{c.Name}, c.Args...), " ") }

// Stream runs c and calls onLine for every line of combined stdout/stderr.
// It returns the command's exit error, if any.
func Stream(ctx context.Context, c Command, onLine func(string)) error {
	cmd := exec.CommandContext(ctx, c.Name, c.Args...)
	cmd.Dir = c.Dir
	cmd.Env = append(os.Environ(), c.Env...)
	cmd.Stdin = nil

	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		pw.Close()
		done <- err
	}()

	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for sc.Scan() {
		onLine(strings.TrimRight(sc.Text(), "\r"))
	}
	if sc.Err() != nil {
		_, _ = io.Copy(io.Discard, pr) // keep draining so the process can exit
	}
	return <-done
}

// PlaybookCommand builds the ansible-playbook invocation for the playbook in
// dir. All configuration lives in that directory; nothing is passed here
// except an optional inventory override and user-supplied extra arguments.
func PlaybookCommand(dir, inventory string, extra []string) Command {
	args := []string{}
	if inventory != "" {
		args = append(args, "-i", inventory)
	}
	args = append(args, "site.yml")
	args = append(args, extra...)
	return Command{
		Name: "ansible-playbook",
		Args: args,
		Dir:  dir,
		Env: []string{
			"ANSIBLE_CONFIG=" + filepath.Join(dir, "ansible.cfg"),
			"ANSIBLE_NOCOLOR=1",
			"ANSIBLE_FORCE_COLOR=0",
			"ANSIBLE_STDOUT_CALLBACK=default", // the parser expects this format
			"PYTHONUNBUFFERED=1",              // line-by-line output through the pipe
		},
	}
}
