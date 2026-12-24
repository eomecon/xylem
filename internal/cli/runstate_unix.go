// SPDX-License-Identifier: MIT
// AI-Generated: true

//go:build unix

package cli

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func processStillAlive(pid int) bool {
	if pid <= 1 || zombie(pid) {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	return p.Signal(syscall.Signal(0)) == nil
}

// zombie reports a Linux process that has exited and is waiting to be reaped.
// A zombie no longer holds a listen socket. kill(pid, 0) still succeeds for it.
func zombie(pid int) bool {
	body, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	text := string(body)
	i := strings.LastIndex(text, ")")
	if i < 0 || i+2 >= len(text) {
		return false
	}
	return text[i+2] == 'Z'
}

// signalReload asks pid to re-read its config. It does not look up a port
// and it does not signal any other process.
func signalReload(pid int) error {
	if pid <= 1 {
		return errGatewayMismatch
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Signal(syscall.SIGHUP)
}

// signalStop stops only pid. It does not look up a port and it does not
// signal any other process.
func signalStop(pid int) error {
	if pid <= 1 {
		return errGatewayMismatch
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	if err := p.Signal(syscall.SIGTERM); err != nil {
		if processStillAlive(pid) {
			return err
		}
		return nil
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if !processStillAlive(pid) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := p.Kill(); err != nil && processStillAlive(pid) {
		return err
	}
	time.Sleep(100 * time.Millisecond)
	if processStillAlive(pid) {
		return fmt.Errorf("process %d did not exit", pid)
	}
	return nil
}
