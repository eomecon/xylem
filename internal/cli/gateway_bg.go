// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/eomecon/xylem/internal/core"
	"github.com/eomecon/xylem/internal/i18n"
)

// Background start for `xylem gateway`. The parent checks the port, starts a
// detached `xylem serve` child, and returns only after that child owns the
// listen socket. The state file stores the child's pid. `xylem serve` itself
// stays in the foreground and does not write the state file.

const gatewayLogFile = "gateway.log"

// gatewayReadyTimeout covers the child's model-table sync, which happens
// before Listen. A shorter wait would stop a gateway that is still starting.
var gatewayReadyTimeout = 2 * time.Minute

var (
	spawnGatewayFn      = defaultSpawnGateway
	gatewayExecutableFn = currentExecutable
)

// StartBackgroundGateway starts the same gateway as `xylem serve` and returns.
// It prints the listen address, the listening child's pid, and the log path.
// The state file records that child, not this process.
// A busy port returns an error and does not signal any process.
func StartBackgroundGateway(addr string) error {
	port, err := PortFromAddr(addr)
	if err != nil {
		return err
	}
	busy, err := portBusyFn(port)
	if err != nil {
		return err
	}
	if busy {
		return errors.New(i18n.Tf("gateway.port_busy", port))
	}
	if recordedLocalRunning() {
		return errors.New(i18n.T("gateway.already_running"))
	}
	logPath := gatewayLogPath()
	pid, err := spawnGatewayFn(addr, logPath)
	if err != nil {
		return errors.New(i18n.Tf("gateway.start_failed", err))
	}
	if pid <= 1 || pid == os.Getpid() {
		return errors.New(i18n.T("gateway.bad_pid"))
	}
	if err := waitGatewayReady(port, pid); err != nil {
		stopStartedChild(pid)
		return err
	}
	if !gatewayChildReady(pid, port) {
		stopStartedChild(pid)
		return errors.New(i18n.Tf("gateway.exited", logPath))
	}
	exe, err := gatewayExecutableFn()
	if err != nil {
		stopStartedChild(pid)
		return errors.New(i18n.Tf("gateway.state_failed", err))
	}
	st := GatewayRun{
		Kind:   kindLocal,
		PID:    pid,
		Addr:   addr,
		Args:   []string{"serve", "--addr", addr},
		Binary: exe,
	}
	if err := writeGatewayRun(st); err != nil {
		stopStartedChild(pid)
		return errors.New(i18n.Tf("gateway.state_failed", err))
	}
	fmt.Fprintln(cliOut, i18n.Tf("gateway.started", listenDisplay(addr)))
	fmt.Fprintln(cliOut, i18n.Tf("gateway.pid", pid))
	fmt.Fprintln(cliOut, i18n.Tf("gateway.log", logPath))
	return nil
}

func gatewayLogPath() string {
	return core.ClientPath(gatewayLogFile)
}

func listenDisplay(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func currentExecutable() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}

func defaultSpawnGateway(addr, logPath string) (int, error) {
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return 0, err
	}
	logFile, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	defer logFile.Close()
	exe, err := gatewayExecutableFn()
	if err != nil {
		return 0, err
	}
	cmd := exec.Command(exe, "serve", "--addr", addr)
	cmd.Env = os.Environ()
	cmd.Stdin = nil
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	// The parent returns and exits. Release keeps this process from waiting
	// on the listener. The child is in its own session, so it keeps running.
	_ = cmd.Process.Release()
	return pid, nil
}

func waitGatewayReady(port, pid int) error {
	deadline := time.Now().Add(gatewayReadyTimeout)
	for {
		if !processStillAlive(pid) {
			return errors.New(i18n.Tf("gateway.exited", gatewayLogPath()))
		}
		if gatewayChildReady(pid, port) {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New(i18n.Tf("gateway.not_ready", port, gatewayLogPath()))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// gatewayChildReady reports that pid is the process listening on port.
// On Linux the listen socket must belong to pid. Elsewhere a live child and
// an accepting port are the best confirmation available.
func gatewayChildReady(pid, port int) bool {
	owned, supported := listeningSocketOwned(pid, port)
	if supported {
		return owned
	}
	busy, err := portBusyFn(port)
	return err == nil && busy
}

// stopStartedChild stops the process this call just spawned, when it is still
// running. It does not signal pid 1 or this process. A recorded pid from the
// state file is not passed here: update refuses that pid when the command
// line cannot be confirmed.
func stopStartedChild(pid int) {
	if pid <= 1 || pid == os.Getpid() || !processStillAlive(pid) {
		return
	}
	_ = signalStop(pid)
}

// listeningSocketOwned reports whether pid holds a TCP listen socket on port.
// supported is false when this OS does not expose the socket table.
func listeningSocketOwned(pid, port int) (owned, supported bool) {
	if runtime.GOOS != "linux" || pid <= 1 {
		return false, false
	}
	inodes := listenInodes(port)
	if inodes == nil {
		return false, false
	}
	fdDir := fmt.Sprintf("/proc/%d/fd", pid)
	entries, err := os.ReadDir(fdDir)
	if err != nil {
		return false, true
	}
	for _, entry := range entries {
		target, err := os.Readlink(filepath.Join(fdDir, entry.Name()))
		if err != nil || !strings.HasPrefix(target, "socket:[") || !strings.HasSuffix(target, "]") {
			continue
		}
		inode := strings.TrimSuffix(strings.TrimPrefix(target, "socket:["), "]")
		if inodes[inode] {
			return true, true
		}
	}
	return false, true
}

// listenInodes returns the socket inodes in TCP LISTEN state for port.
// A nil map means the socket table could not be read.
// /proc/net/tcp columns after split: 1 local address, 3 state, 9 inode.
func listenInodes(port int) map[string]bool {
	inodes := map[string]bool{}
	saw := false
	for _, path := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		body, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		saw = true
		lines := strings.Split(string(body), "\n")
		for _, line := range lines[1:] {
			fields := strings.Fields(line)
			if len(fields) < 10 || fields[3] != "0A" {
				continue
			}
			local := fields[1]
			colon := strings.LastIndex(local, ":")
			if colon < 0 {
				continue
			}
			n, err := strconv.ParseUint(local[colon+1:], 16, 16)
			if err != nil || int(n) != port {
				continue
			}
			inodes[fields[9]] = true
		}
	}
	if !saw {
		return nil
	}
	return inodes
}
