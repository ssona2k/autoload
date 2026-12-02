# Ansible course final project — dashboard bootstrap

## Goal
One command turns an empty Debian machine into a server running a dashboard app.
A Go CLI with a polished TUI shows every step live, then proves idempotency.

## Course requirements (must hold)
- Idempotent: second run reports `changed=0`
- Infrastructure as code, single source of truth
- No shell scripts, no chains of `shell`/`command` tasks
  - If unavoidable: use `creates:` or `changed_when:`
- Tested on an empty machine (Debian VM)

## Hard rule: Go orchestrates, Ansible configures
- Go: detect control-node OS, install Ansible if missing, run playbook, render TUI, verify idempotency
- Ansible: everything on the target (packages, users, web server, app, firewall, services)
- No config values in Go (ports, paths, package lists) — they live in `group_vars/`

## Targets
- Control node: macOS (dev) or Debian (final run, `connection: local`)
- Managed node: Debian only
- OS branching on target via Ansible facts (`ansible_os_family`) + `vars/<OS>.yml`

## Structure
```
.
├── cmd/bootstrap/main.go     # Go CLI entry
├── internal/
│   ├── bootstrap/            # OS detect + Ansible install
│   ├── runner/               # run ansible-playbook, stream lines
│   └── tui/                  # Bubble Tea model + Lip Gloss styles
├── ansible/
│   ├── site.yml
│   ├── inventory.ini
│   ├── group_vars/all.yml    # single source of truth
│   └── roles/
│       ├── common/
│       ├── webserver/        # Caddy or Nginx, templated config + handler
│       ├── dashboard/        # dashboard app (decide: Homer / Homepage / Uptime Kuma)
│       └── firewall/         # ufw
├── Vagrantfile               # empty Debian test VM
└── demo.tape                 # VHS script for backup video
```

## Go stack
- bubbletea, lipgloss, bubbles (spinner)
- Stream `ansible-playbook` stdout line by line (`ANSIBLE_NOCOLOR=1`)
- Parse `TASK [..]`, `ok:`, `changed:`, `fatal:` → step list with ✓ ● ✗
- Run 2: verify `changed=0` per host (JSON callback or recap parse) → "IDEMPOTENT ✓"
- `--plain` flag: raw Ansible output fallback
- Bootstrap: `exec.LookPath("ansible-playbook")` first; darwin → brew, linux → apt
- Cross-compile: `GOOS=linux GOARCH=amd64 go build`

## Build order (finished first, fancy later)
1. Playbook works on empty Vagrant VM, second run `changed=0` → copy as backup
2. Minimal Go runner (plain output + idempotency check)
3. TUI
4. Bootstrap OS detection
5. VHS demo recording

## Demo flow
1. Purpose in one sentence, introduce self, start run
2. Talk roles/templates/vars while it runs
3. Open dashboard in browser
4. Second run → `changed=0`
5. Change one variable → only that task changes
