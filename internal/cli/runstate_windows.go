// SPDX-License-Identifier: MIT
// AI-Generated: true

//go:build windows

package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// detachedProcess is Windows DETACHED_PROCESS (0x8). The child does not keep
// the parent's console, so the parent can return. CREATE_NO_WINDOW is ignored
// when this flag is set.
const detachedProcess = 0x00000008

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | detachedProcess,
	}
}

func processStillAlive(pid int) bool {
	if pid <= 1 {
		return false
	}
	out, err := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/NH").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), strconv.Itoa(pid))
}

// signalReload is unavailable on Windows: there is no SIGHUP, and the
// command line cannot be confirmed, so the caller must not signal pid.
func signalReload(pid int) error {
	return errReloadUnsupported
}

// signalStop stops only pid. Windows cannot confirm the command line, so
// planRestart refuses local restarts before this runs.
func signalStop(pid int) error {
	if pid <= 1 {
		return errGatewayMismatch
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	if err := p.Kill(); err != nil && processStillAlive(pid) {
		return err
	}
	if processStillAlive(pid) {
		return fmt.Errorf("process %d did not exit", pid)
	}
	return nil
}
