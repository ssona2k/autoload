package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"autoload/internal/app"
	"autoload/internal/bootstrap"
	"autoload/internal/runner"
)

const output = `PLAY [Bootstrap dashboard server] ***
TASK [Gathering Facts] ***
ok: [localhost]
TASK [common : Install base packages] ***
changed: [localhost]
TASK [webserver : Template dashboard site config] ***
changed: [localhost]
TASK [dashboard : Unpack Homer release] ***
skipping: [localhost]
TASK [firewall : Allow required TCP ports] ***
changed: [localhost] => (item=22)
RUNNING HANDLER [webserver : Reload nginx] ***
changed: [localhost]
TASK [Show dashboard address] ***
ok: [localhost] => {
    "msg": "Dashboard ready at http://10.0.2.15:80/"
}
PLAY RECAP ***
localhost                  : ok=6    changed=4    unreachable=0    failed=0    skipped=1    rescued=0    ignored=0`

func send(m tea.Model, msgs ...any) tea.Model {
	for _, msg := range msgs {
		m, _ = m.Update(msg)
	}
	return m
}

func feedRun(m tea.Model, n int, out string) tea.Model {
	m = send(m, app.RunStartMsg{N: n, Title: map[int]string{1: "apply", 2: "verify idempotency"}[n]})
	var p runner.Parser
	for _, line := range strings.Split(out, "\n") {
		m = send(m, app.RunLineMsg{N: n, Line: line})
		for _, ev := range p.Parse(line) {
			m = send(m, app.RunEventMsg{N: n, Event: ev})
		}
	}
	return m
}

func TestViewFlow(t *testing.T) {
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	var m tea.Model = model{cancel: cancel, spin: spinner.New(), started: time.Now()}
	m = send(m,
		tea.WindowSizeMsg{Width: 90, Height: 40},
		app.PlatformMsg{Platform: bootstrap.Platform{OS: "linux", Arch: "arm64", Name: "Debian GNU/Linux 13 (trixie)"}},
		app.AnsibleMsg{Version: "ansible-playbook [core 2.19.4]"},
		app.WorkdirMsg{Dir: "/tmp/autoload-123", Embedded: true},
	)

	m = feedRun(m, 1, strings.Replace(output, "PLAY RECAP", "XX", 1)) // mid-run: no recap yet
	live := m.View()
	t.Log("\n" + live)
	for _, want := range []string{"Run 1 · apply", "Install base packages", "Reload nginx (handler)", "Dashboard ready"} {
		if !strings.Contains(live, want) {
			t.Errorf("live view missing %q", want)
		}
	}

	m = send(m, app.RunDoneMsg{N: 1})
	idem := strings.NewReplacer("changed: [localhost]", "ok: [localhost]", "changed=4", "changed=0").Replace(output)
	m = feedRun(m, 2, idem)
	m = send(m, app.RunDoneMsg{N: 2}, app.DoneMsg{Result: app.Result{Idempotent: true, Notes: []string{"Dashboard ready at http://10.0.2.15:80/"}}})
	final := m.View()
	t.Log("\n" + final)
	for _, want := range []string{"IDEMPOTENT ✓", "Run 1 · apply", "4 changed", "Run 2 · verify idempotency", "0 changed", "→ Dashboard ready"} {
		if !strings.Contains(final, want) {
			t.Errorf("final view missing %q", want)
		}
	}
}

func TestFailedTaskAlwaysShown(t *testing.T) {
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	var m tea.Model = model{cancel: cancel, spin: spinner.New(), started: time.Now()}
	var out strings.Builder
	for i := 0; i < 12; i++ {
		fmt.Fprintf(&out, "TASK [common : Changed %d] ***\nchanged: [localhost]\n", i)
	}
	out.WriteString("RUNNING HANDLER [webserver : Reload nginx] ***\n")
	out.WriteString(`fatal: [localhost]: FAILED! => {"changed": false, "msg": "Unable to reload service nginx"}` + "\n")
	m = feedRun(m, 1, out.String())
	m = send(m, app.RunDoneMsg{N: 1, Err: fmt.Errorf("boom")}, app.DoneMsg{Result: app.Result{Err: fmt.Errorf("boom")}})
	v := m.View()
	for _, want := range []string{"Reload nginx", "Unable to reload service nginx", "and 4 more changed"} {
		if !strings.Contains(v, want) {
			t.Errorf("view missing %q:\n%s", want, v)
		}
	}
}

func TestInstallFailureShowsAptOutput(t *testing.T) {
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	var m tea.Model = model{cancel: cancel, spin: spinner.New(), started: time.Now()}
	err := fmt.Errorf("installing Ansible (apt-get update): exit status 100")
	m = send(m,
		app.InstallStartMsg{Method: "apt"},
		app.InstallLineMsg{Line: "E: The repository 'cdrom://[Debian GNU/Linux 13] trixie Release' does not have a Release file."},
		app.InstallDoneMsg{Err: err},
		app.DoneMsg{Result: app.Result{Err: err}},
	)
	if v := m.View(); !strings.Contains(v, "E: The repository 'cdrom://") {
		t.Errorf("apt error not shown:\n%s", v)
	}
}
