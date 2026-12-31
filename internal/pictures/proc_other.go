//go:build !unix

package pictures

import "os/exec"

func ownGroup(*exec.Cmd) {}
