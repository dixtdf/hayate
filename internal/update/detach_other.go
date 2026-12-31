//go:build !linux

package update

import "os/exec"

func detach(cmd *exec.Cmd) {}
