package bootstrap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func TestParseOSRelease(t *testing.T) {
	kv := parseOSRelease(strings.NewReader(`PRETTY_NAME="Debian GNU/Linux 13 (trixie)"
NAME="Debian GNU/Linux"
VERSION_ID="13"
ID=debian
# comment
HOME_URL="https://www.debian.org/"
`))
	if kv["ID"] != "debian" || kv["PRETTY_NAME"] != "Debian GNU/Linux 13 (trixie)" || kv["VERSION_ID"] != "13" {
		t.Errorf("parsed %v", kv)
	}
}

func TestDebianFamily(t *testing.T) {
	cases := map[Platform]bool{
		{ID: "debian"}:                             true,
		{ID: "ubuntu", IDLike: "debian"}:           true,
		{ID: "linuxmint", IDLike: "ubuntu debian"}: true,
		{ID: "fedora"}:                             false,
		{ID: "macos"}:                              false,
	}
	for p, want := range cases {
		if p.DebianFamily() != want {
			t.Errorf("%+v: DebianFamily = %v", p, !want)
		}
	}
}

func TestExtractTo(t *testing.T) {
	src := fstest.MapFS{
		"site.yml":                    {Data: []byte("---\n")},
		"roles/common/tasks/main.yml": {Data: []byte("- name: x\n")},
	}
	dir := t.TempDir()
	if err := ExtractTo(src, dir); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "roles/common/tasks/main.yml"))
	if err != nil || string(b) != "- name: x\n" {
		t.Errorf("extracted file = %q, %v", b, err)
	}
}
