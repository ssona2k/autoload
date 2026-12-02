// Package bootstrap prepares the control node: it detects the OS, makes sure
// the process can configure the machine, installs Ansible if it is missing
// and unpacks the embedded playbook. It never configures the target itself.
package bootstrap

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"autoload/internal/runner"
)

// Platform describes the control node.
type Platform struct {
	OS, Arch string
	ID       string // os-release ID, e.g. "debian"; "macos" on darwin
	IDLike   string // os-release ID_LIKE
	Name     string // human name, e.g. "Debian GNU/Linux 13 (trixie)"
}

func (p Platform) String() string {
	name := p.Name
	if name == "" {
		name = p.OS
	}
	return fmt.Sprintf("%s · %s/%s", name, p.OS, p.Arch)
}

// DebianFamily reports whether apt can be used to install Ansible.
func (p Platform) DebianFamily() bool {
	return p.ID == "debian" || p.ID == "ubuntu" || strings.Contains(" "+p.IDLike+" ", " debian ")
}

func Detect() Platform {
	p := Platform{OS: runtime.GOOS, Arch: runtime.GOARCH}
	switch p.OS {
	case "linux":
		if f, err := os.Open("/etc/os-release"); err == nil {
			kv := parseOSRelease(f)
			f.Close()
			p.ID, p.IDLike, p.Name = kv["ID"], kv["ID_LIKE"], kv["PRETTY_NAME"]
		}
	case "darwin":
		p.ID, p.Name = "macos", "macOS"
		if out, err := exec.Command("sw_vers", "-productVersion").Output(); err == nil {
			p.Name = "macOS " + strings.TrimSpace(string(out))
		}
	}
	return p
}

func parseOSRelease(r io.Reader) map[string]string {
	kv := map[string]string{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok || strings.HasPrefix(k, "#") {
			continue
		}
		if u, err := strconv.Unquote(v); err == nil {
			v = u
		} else {
			v = strings.Trim(v, `'"`)
		}
		kv[k] = v
	}
	return kv
}

// ReexecAsRoot replaces the current process with `sudo <self> <args>` when
// running on Linux as a normal user. Ansible configures this very machine
// (connection: local) and apt needs root, so asking once up front is simplest.
// On macOS the playbook targets a remote host, so no root is needed.
func ReexecAsRoot() error {
	if runtime.GOOS != "linux" || os.Geteuid() == 0 {
		return nil
	}
	sudo, err := exec.LookPath("sudo")
	if err != nil {
		return errors.New("must run as root: sudo not found, re-run as root")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	args := append([]string{"sudo", "--", self}, os.Args[1:]...)
	return syscall.Exec(sudo, args, os.Environ())
}

// AnsibleVersion returns the first line of `ansible-playbook --version`,
// or an error if ansible-playbook is not on PATH.
func AnsibleVersion(ctx context.Context) (string, error) {
	path, err := exec.LookPath("ansible-playbook")
	if err != nil {
		return "", err
	}
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return "", fmt.Errorf("%s --version: %w", path, err)
	}
	first, _, _ := strings.Cut(string(out), "\n")
	return strings.TrimSpace(first), nil
}

// InstallCommands returns the commands that install Ansible on this control
// node and a short description of the method.
func InstallCommands(p Platform) ([]runner.Command, string, error) {
	switch {
	case p.OS == "darwin":
		if _, err := exec.LookPath("brew"); err != nil {
			return nil, "", errors.New("ansible-playbook not found and Homebrew is missing: install Homebrew (https://brew.sh) or Ansible, then re-run")
		}
		return []runner.Command{{
			Name: "brew", Args: []string{"install", "ansible"},
			Env: []string{"HOMEBREW_NO_ENV_HINTS=1"},
		}}, "Homebrew", nil
	case p.OS == "linux" && p.DebianFamily():
		env := []string{"DEBIAN_FRONTEND=noninteractive"}
		return []runner.Command{
			{Name: "apt-get", Args: []string{"update"}, Env: env},
			{Name: "apt-get", Args: []string{"install", "-y", "ansible"}, Env: env},
		}, "apt", nil
	default:
		return nil, "", fmt.Errorf("ansible-playbook not found and %s is not supported for automatic install: install Ansible, then re-run", p)
	}
}

// ExtractTo writes the playbook filesystem into dir, creating it if needed.
func ExtractTo(src fs.FS, dir string) error {
	return fs.WalkDir(src, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(path))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := fs.ReadFile(src, path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// Extract unpacks the playbook into a fresh private temp directory. The
// directory is not world-writable, so Ansible honours its ansible.cfg.
func Extract(src fs.FS) (dir string, cleanup func(), err error) {
	dir, err = os.MkdirTemp("", "autoload-")
	if err != nil {
		return "", nil, err
	}
	cleanup = func() { os.RemoveAll(dir) }
	if err := ExtractTo(src, dir); err != nil {
		cleanup()
		return "", nil, err
	}
	return dir, cleanup, nil
}
