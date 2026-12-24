// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/eomecon/xylem/internal/core"
	"github.com/eomecon/xylem/internal/i18n"
)

// gateway-run.json is written by `xylem gateway` and `xylem docker` into the
// config directory. `xylem gateway` records the child that is listening, then
// returns. `xylem serve` stays in the foreground and does not write this file.
// `xylem update` restarts only what this file still matches.
// Without the gateway argument that restart happens only after the binary
// was replaced. With the gateway argument, a still-matching live gateway is
// restarted even when the binary is already current.
// A missing file, or a file that does not match a live process or container,
// means the binary is handled and the gateway is left alone.

const gatewayRunFile = "gateway-run.json"

const (
	kindLocal     = "local"
	kindContainer = "container"
)

// GatewayRun is the on-disk record of a gateway this CLI started.
type GatewayRun struct {
	Kind      string   `json:"kind"`
	PID       int      `json:"pid,omitempty"`
	Addr      string   `json:"addr,omitempty"`
	Args      []string `json:"args,omitempty"`
	Binary    string   `json:"binary,omitempty"`
	Container string   `json:"container,omitempty"`
	Image     string   `json:"image,omitempty"`
	HostPort  int      `json:"host_port,omitempty"`
	DataDir   string   `json:"data_dir,omitempty"`
	User      string   `json:"user,omitempty"`
}

// RestartAction is the restart update decided to perform.
type RestartAction struct {
	Kind    string
	Run     GatewayRun
	Release *releaseInfo
}

var (
	errGatewayNotRunning = errors.New("recorded gateway is not running")
	errGatewayMismatch   = errors.New("recorded gateway does not match a running gateway")
	errReloadUnsupported = errors.New("reload is not supported on this platform")
)

var (
	cliOut io.Writer = os.Stdout
	cliErr io.Writer = os.Stderr
)

var (
	processMatchesFn   = defaultProcessMatches
	containerRunningFn = defaultContainerRunning
	applyRestartFn     = defaultApplyRestart
	portBusyFn         = defaultPortBusy
)

func gatewayRunPath() string {
	return core.ClientPath(gatewayRunFile)
}

func removeGatewayRun() error {
	err := os.Remove(gatewayRunPath())
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func writeGatewayRun(st GatewayRun) error {
	dir := core.ClientDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	body, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	path := gatewayRunPath()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readGatewayRun() (GatewayRun, bool, error) {
	f, err := os.Open(gatewayRunPath())
	if err != nil {
		if os.IsNotExist(err) {
			return GatewayRun{}, false, nil
		}
		return GatewayRun{}, false, err
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return GatewayRun{}, false, err
	}
	var st GatewayRun
	if err := json.Unmarshal(body, &st); err != nil {
		return GatewayRun{}, false, nil
	}
	if st.Kind != kindLocal && st.Kind != kindContainer {
		return GatewayRun{}, false, nil
	}
	return st, true, nil
}

// PortFromAddr returns the numeric port of a listen address such as ":10178"
// or "127.0.0.1:8080".
func PortFromAddr(addr string) (int, error) {
	_, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return 0, errors.New(i18n.Tf("gateway.port_unknown", addr))
	}
	n, err := strconv.Atoi(portText)
	if err != nil || n < 1 || n > 65535 {
		return 0, errors.New(i18n.Tf("gateway.port_unknown", addr))
	}
	return n, nil
}

// defaultPortBusy reports whether something accepts connections on port.
// It dials loopback only. It does not listen and it does not send a signal.
func defaultPortBusy(port int) (bool, error) {
	if port < 1 || port > 65535 {
		return false, errors.New(i18n.T("docker.bad_port"))
	}
	for _, host := range []string{"127.0.0.1", "::1"} {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 200*time.Millisecond)
		if err != nil {
			continue
		}
		conn.Close()
		return true, nil
	}
	return false, nil
}

func isProtectedContainer(name string) bool {
	switch name {
	case "xylem-gateway-gateway-1", "xylem-kq-db":
		return true
	default:
		return false
	}
}

func planRestart(st GatewayRun, present bool) (RestartAction, bool) {
	if !present {
		return RestartAction{}, false
	}
	switch st.Kind {
	case kindLocal:
		if st.PID <= 1 || st.Addr == "" || !processMatchesFn(st) {
			return RestartAction{}, false
		}
		return RestartAction{Kind: kindLocal, Run: st}, true
	case kindContainer:
		if st.Container == "" || isProtectedContainer(st.Container) {
			return RestartAction{}, false
		}
		running, err := containerRunningFn(st.Container)
		if err != nil || !running {
			return RestartAction{}, false
		}
		return RestartAction{Kind: kindContainer, Run: st}, true
	default:
		return RestartAction{}, false
	}
}

// restartAfterUpgrade restarts a recorded gateway that is still running.
// replaced selects the message: true means the binary on disk is the new one.
// No state, or a state that does not match a live gateway: say so and do not
// start or stop anything. A gateway that is not running is not started.
func restartAfterUpgrade(rel *releaseInfo, replaced bool) int {
	manualKey := "update.manual_restart"
	failKey := "update.restart_failed"
	localKey := "update.restarted_local"
	containerKey := "update.restarted_container"
	if !replaced {
		manualKey = "update.manual_restart_current"
		failKey = "update.restart_failed_current"
		localKey = "update.restarted_local_current"
		containerKey = "update.restarted_container_current"
	}
	manual := func() {
		fmt.Fprintln(cliOut, i18n.T(manualKey))
	}
	st, ok, err := readGatewayRun()
	if err != nil || !ok {
		manual()
		return 0
	}
	action, do := planRestart(st, true)
	if !do {
		manual()
		return 0
	}
	action.Release = rel
	if err := applyRestartFn(action); err != nil {
		if errors.Is(err, errGatewayNotRunning) || errors.Is(err, errGatewayMismatch) {
			manual()
			return 0
		}
		fmt.Fprintln(cliErr, i18n.Tf(failKey, err))
		return 1
	}
	switch action.Kind {
	case kindLocal:
		fmt.Fprintln(cliOut, i18n.Tf(localKey, action.Run.Addr))
	case kindContainer:
		fmt.Fprintln(cliOut, i18n.Tf(containerKey, action.Run.Container))
	}
	return 0
}

func defaultApplyRestart(action RestartAction) error {
	switch action.Kind {
	case kindLocal:
		return restartLocal(action.Run)
	case kindContainer:
		return recreateContainer(action.Run, action.Release)
	default:
		return errGatewayMismatch
	}
}

func restartLocal(st GatewayRun) error {
	if st.PID <= 1 || st.Addr == "" || !processMatchesFn(st) {
		return errGatewayMismatch
	}
	port, err := PortFromAddr(st.Addr)
	if err != nil {
		return errGatewayMismatch
	}
	if err := signalStop(st.PID); err != nil {
		return err
	}
	if processStillAlive(st.PID) {
		return fmt.Errorf("process %d did not exit", st.PID)
	}
	if err := waitPortFree(port); err != nil {
		return err
	}
	return StartBackgroundGateway(st.Addr)
}

// waitPortFree gives the stopped process a moment to drop the listen socket.
// When the port stays busy, the recorded gateway is already stopped and
// whoever holds the port now is left alone.
func waitPortFree(port int) error {
	deadline := time.Now().Add(2 * time.Second)
	for {
		busy, err := portBusyFn(port)
		if err != nil {
			return err
		}
		if !busy {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New(i18n.Tf("gateway.port_busy", port))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func defaultProcessMatches(st GatewayRun) bool {
	if st.Kind != kindLocal || st.PID <= 1 || st.Addr == "" {
		return false
	}
	line, err := processCommandLine(st.PID)
	if err != nil {
		return false
	}
	return commandLineMatches(line, st)
}

func commandLineMatches(line string, st GatewayRun) bool {
	line = strings.TrimSpace(line)
	if line == "" || st.Addr == "" {
		return false
	}
	return strings.Contains(line, "xylem") && strings.Contains(line, st.Addr)
}

// processCommandLine returns the command line of pid. Failure means the
// process cannot be confirmed, so the caller must not signal it.
func processCommandLine(pid int) (string, error) {
	if pid <= 1 {
		return "", errGatewayMismatch
	}
	switch runtime.GOOS {
	case "linux":
		body, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if err != nil {
			return "", err
		}
		return string(bytes.ReplaceAll(body, []byte{0}, []byte{' '})), nil
	case "darwin":
		out, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "args=").Output()
		if err != nil {
			return "", err
		}
		return string(out), nil
	default:
		// Windows tasklist does not show arguments, so a pid cannot be tied
		// back to the recorded address. Treat that as not confirmed.
		return "", errGatewayMismatch
	}
}
