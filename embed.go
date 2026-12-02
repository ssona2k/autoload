// Package autoload embeds the Ansible playbook so the CLI is a single
// self-contained binary: copy it to a machine and run it.
package autoload

import (
	"embed"
	"io/fs"
)

//go:embed ansible
var embedded embed.FS

// Playbook returns the embedded ansible/ directory as its own filesystem root.
func Playbook() fs.FS {
	sub, err := fs.Sub(embedded, "ansible")
	if err != nil {
		panic(err) // only possible if the embed directive above is wrong
	}
	return sub
}
