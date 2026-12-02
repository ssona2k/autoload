package runner

import (
	"strings"
	"testing"
)

const firstRun = `
PLAY [Bootstrap dashboard server] **********************************************

TASK [Gathering Facts] *********************************************************
ok: [localhost]

TASK [Load OS-specific variables] **********************************************
ok: [localhost]

TASK [common : Install base packages] ******************************************
changed: [localhost]

TASK [firewall : Allow required TCP ports] *************************************
ok: [localhost] => (item=22)
changed: [localhost] => (item=80)

TASK [dashboard : Unpack Homer release] ****************************************
skipping: [localhost]

RUNNING HANDLER [webserver : Reload nginx] *************************************
changed: [localhost]

TASK [Check that the dashboard answers over HTTP] ******************************
FAILED - RETRYING: [localhost]: Check that the dashboard answers over HTTP (5 retries left).
ok: [localhost]

TASK [Show dashboard address] **************************************************
ok: [localhost] => {
    "msg": "Dashboard ready at http://10.0.2.15:80/"
}

PLAY RECAP *********************************************************************
localhost                  : ok=8    changed=3    unreachable=0    failed=0    skipped=1    rescued=0    ignored=0
`

func feed(t *testing.T, out string) *State {
	t.Helper()
	var p Parser
	s := NewState()
	for _, line := range strings.Split(out, "\n") {
		for _, e := range p.Parse(line) {
			s.Apply(e)
		}
	}
	return s
}

func TestParseFirstRun(t *testing.T) {
	s := feed(t, firstRun)

	if s.Play != "Bootstrap dashboard server" {
		t.Errorf("play = %q", s.Play)
	}
	want := []struct {
		role, name string
		handler    bool
		status     Status
	}{
		{"", "Gathering Facts", false, OK},
		{"", "Load OS-specific variables", false, OK},
		{"common", "Install base packages", false, Changed},
		{"firewall", "Allow required TCP ports", false, Changed},
		{"dashboard", "Unpack Homer release", false, Skipped},
		{"webserver", "Reload nginx", true, Changed},
		{"", "Check that the dashboard answers over HTTP", false, OK},
		{"", "Show dashboard address", false, OK},
	}
	if len(s.Tasks) != len(want) {
		t.Fatalf("got %d tasks, want %d", len(s.Tasks), len(want))
	}
	for i, w := range want {
		g := s.Tasks[i]
		if g.Role != w.role || g.Name != w.name || g.Handler != w.handler || g.Status != w.status {
			t.Errorf("task %d = %+v, want %+v", i, *g, w)
		}
	}
	if got := s.Tasks[7].Msgs; len(got) != 1 || got[0] != "Dashboard ready at http://10.0.2.15:80/" {
		t.Errorf("debug msg = %q", got)
	}
	if len(s.Recaps) != 1 || s.Recaps[0] != (Recap{Host: "localhost", OK: 8, Changed: 3, Skipped: 1}) {
		t.Errorf("recap = %+v", s.Recaps)
	}
	if s.Idempotent() {
		t.Error("run with changed=3 reported idempotent")
	}
	if _, changed, failed := s.Counts(); changed != 3 || failed != 0 {
		t.Errorf("counts changed=%d failed=%d", changed, failed)
	}
}

func TestParseIdempotentRecap(t *testing.T) {
	s := feed(t, `
PLAY RECAP *********************************************************************
localhost                  : ok=22   changed=0    unreachable=0    failed=0    skipped=1    rescued=0    ignored=0
`)
	if !s.Idempotent() {
		t.Error("changed=0 run not reported idempotent")
	}
}

func TestParseFatal(t *testing.T) {
	s := feed(t, `
TASK [webserver : Install nginx] ***********************************************
[ERROR]: Task failed: Module failed: No package matching 'nginxx' is available
fatal: [localhost]: FAILED! => {"changed": false, "msg": "No package matching 'nginxx' is available"}

PLAY RECAP *********************************************************************
localhost                  : ok=3    changed=0    unreachable=0    failed=1    skipped=0    rescued=0    ignored=0
`)
	task := s.Tasks[0]
	if task.Status != Failed || len(task.Msgs) != 1 || task.Msgs[0] != "No package matching 'nginxx' is available" {
		t.Errorf("task = %+v", *task)
	}
	if !s.Failed() || s.Idempotent() {
		t.Error("failed run: Failed()/Idempotent() wrong")
	}
}

func TestParseFailedLoopItem(t *testing.T) {
	s := feed(t, `
TASK [firewall : Allow required TCP ports] *************************************
ok: [localhost] => (item=22)
failed: [localhost] (item=80) => {"ansible_loop_var": "item", "changed": false, "item": "80", "msg": "boom"}
`)
	if task := s.Tasks[0]; task.Status != Failed || task.Msgs[0] != "boom" {
		t.Errorf("task = %+v", *task)
	}
}

func TestNoRecapIsNotIdempotent(t *testing.T) {
	if feed(t, "ERROR! the playbook: site.yml could not be found").Idempotent() {
		t.Error("output without a recap reported idempotent")
	}
}
