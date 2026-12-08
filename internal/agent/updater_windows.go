//go:build windows

package agent

import (
	"os"
	"os/exec"
	"syscall"
)

// restartSelf spawns the updated binary as a detached hidden process with the same CLI arguments and exits.
func restartSelf(execPath string) {
	cmd := exec.Command(execPath, os.Args[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: 0x08000000 | 0x00000200, // CREATE_NO_WINDOW | CREATE_NEW_PROCESS_GROUP
	}
	_ = cmd.Start()
	os.Exit(0)
}
