//go:build !windows

package uvc

import "os/exec"

func hideCommandWindow(*exec.Cmd) {}
