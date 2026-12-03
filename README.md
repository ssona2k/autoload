# autoload

One command turns an empty Debian machine into a server running a dashboard
(nginx + [Homer](https://github.com/homer-dashboard/homer), behind ufw).
A Go CLI with a live TUI runs the Ansible playbook, then runs it again and
proves idempotency (`changed=0`).

**Go orchestrates, Ansible configures.** The playbook is embedded in the
binary; every value (ports, packages, versions, dashboard content) lives in
[`ansible/group_vars/all.yml`](ansible/group_vars/all.yml).

<img width="1274" height="681" alt="Screenshot 2026-12-03 at 9 41 14" src="https://github.com/user-attachments/assets/9cf6191a-275e-469a-8720-7a56a7f82fc8" />


## Prerequisites

Before running the project using the instructions below, make sure Go and Make are installed.

On Debian, install the required packages:

```bash
sudo apt-get update
sudo apt-get -y install golang-go make
```

Verify that both are installed:

```bash
go version
make --version
```

## Run it on a Debian machine

```bash
make dist                                   # builds dist/bootstrap-<os>-<arch>
scp dist/bootstrap-linux-arm64 user@vm:     # arm64 for UTM on Apple Silicon
ssh -t user@vm ./bootstrap-linux-arm64         # asks for sudo, then does everything
```

What happens:

1. Detects the control node (`/etc/os-release`), re-runs itself with `sudo`.
2. Installs Ansible with apt if `ansible-playbook` is missing.
3. **Run 1** applies `site.yml` (`connection: local`): packages, user, nginx,
   Homer, firewall, HTTP check.
4. **Run 2** applies it again and requires `changed=0` → `IDEMPOTENT ✓`.

Then open the URL it prints (`Dashboard ready at http://…`).

## Flags

| Flag | |
|---|---|
| `--plain` | raw Ansible output instead of the TUI (automatic when not a terminal) |
| `--once` | skip the idempotency run |
| `--extract DIR` | write the embedded playbook to `DIR` and exit |
| `--dir DIR` | use an on-disk playbook instead of the embedded one |
| `-i FILE` | inventory override (e.g. a remote host from macOS) |
| `-- ARGS` | passed to `ansible-playbook`, e.g. `-- -e dashboard_title=Demo` or `-- --diff` |

Exit codes: `0` ok · `1` failed · `2` not idempotent · `130` aborted.

## Demo: change one variable

```bash
./bootstrap-linux-arm64 --extract ./ansible
nano ansible/group_vars/all.yml     # e.g. dashboard_title
./bootstrap-linux-arm64 --dir ./ansible         # run 1: only "Template dashboard config" changes
```

## Project structure

- `ansible/` – Ansible playbook, inventory, variables and roles.
- `ansible/roles/common/` – Common server configuration.
- `ansible/roles/firewall/` – Firewall configuration.
- `ansible/roles/webserver/` – Web server configuration.
- `ansible/roles/dashboard/` – Dashboard deployment and configuration.
- `ansible/roles/monitoring/` – Glances system stats API (CPU, RAM, swap, load) for the dashboard's System card.
- `cmd/bootstrap/` – CLI entry point.
- `internal/` – Internal Go packages.
- `Makefile` – Build and development commands.
- `Vagrantfile` – Virtual machine configuration.

Centralized configuration variables are stored in `ansible/group_vars/all.yml`.


## Develop

```bash
make test    # go vet + unit tests
make lint    # ansible syntax check + ansible-lint (production profile)
```
