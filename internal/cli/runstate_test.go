// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/eomecon/xylem/internal/i18n"
)

func saveHooks(t *testing.T) {
	t.Helper()
	processMatches := processMatchesFn
	containerRunning := containerRunningFn
	apply := applyRestartFn
	portBusy := portBusyFn
	install := installUpgradeFn
	interactive := interactiveCheck
	dockerCmd := dockerCombined
	stage := stageLinuxBinaryFn
	look := lookPathDocker
	spawn := spawnGatewayFn
	exeFn := gatewayExecutableFn
	stopFn := signalStopFn
	reloadFn := signalReloadFn
	ready := gatewayReadyTimeout
	out := cliOut
	errOut := cliErr
	t.Cleanup(func() {
		processMatchesFn = processMatches
		containerRunningFn = containerRunning
		applyRestartFn = apply
		portBusyFn = portBusy
		installUpgradeFn = install
		interactiveCheck = interactive
		dockerCombined = dockerCmd
		stageLinuxBinaryFn = stage
		lookPathDocker = look
		spawnGatewayFn = spawn
		gatewayExecutableFn = exeFn
		signalStopFn = stopFn
		signalReloadFn = reloadFn
		gatewayReadyTimeout = ready
		cliOut = out
		cliErr = errOut
	})
}

func useConfigDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	// ServerDir() falls back to ~/.xylem, so isolating HOME also keeps a real
	// config.json out of these tests.
	isolateHome(t)
	t.Setenv("XYLEM_CONFIG_DIR", dir)
	return dir
}

func TestRestartLocalState(t *testing.T) {
	saveHooks(t)
	useConfigDir(t)
	st := GatewayRun{
		Kind: kindLocal,
		PID:  4242,
		Addr: ":19991",
		Args: []string{"gateway", "--addr", ":19991"},
	}
	if err := writeGatewayRun(st); err != nil {
		t.Fatal(err)
	}
	processMatchesFn = func(got GatewayRun) bool { return got.PID == 4242 && got.Addr == ":19991" }
	containerRunningFn = func(string) (bool, error) {
		t.Fatal("container was inspected for a local gateway")
		return false, nil
	}
	var got RestartAction
	applyRestartFn = func(action RestartAction) error {
		got = action
		return nil
	}
	if code := restartAfterUpgrade(nil, true); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got.Kind != kindLocal || got.Run.Addr != ":19991" || len(got.Run.Args) != 3 ||
		got.Run.Args[0] != "gateway" || got.Run.Args[1] != "--addr" || got.Run.Args[2] != ":19991" {
		t.Fatalf("restart action = %+v", got)
	}
}

func TestRestartContainerState(t *testing.T) {
	saveHooks(t)
	dir := useConfigDir(t)
	st := GatewayRun{
		Kind:      kindContainer,
		Container: "xylem-gw-test",
		Image:     "xylem-gateway:test",
		HostPort:  19991,
		DataDir:   dir,
		User:      "1000:1000",
	}
	if err := writeGatewayRun(st); err != nil {
		t.Fatal(err)
	}
	processMatchesFn = func(GatewayRun) bool {
		t.Fatal("process was signaled for a container")
		return false
	}
	containerRunningFn = func(name string) (bool, error) { return name == "xylem-gw-test", nil }
	dockerCombined = func(args ...string) ([]byte, error) {
		t.Fatalf("real docker command %v", args)
		return nil, nil
	}
	var got RestartAction
	applyRestartFn = func(action RestartAction) error {
		got = action
		return nil
	}
	if code := restartAfterUpgrade(&releaseInfo{TagName: "v9.9.9"}, true); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got.Kind != kindContainer || got.Run.Container != "xylem-gw-test" || got.Run.HostPort != 19991 {
		t.Fatalf("restart action = %+v", got)
	}
	if got.Run.User != "1000:1000" || got.Run.DataDir != dir {
		t.Fatalf("container contract lost: %+v", got.Run)
	}
}

func TestMissingStateDoesNotRestart(t *testing.T) {
	saveHooks(t)
	useConfigDir(t)
	applyRestartFn = func(RestartAction) error {
		t.Fatal("restarted without a state file")
		return nil
	}
	var buf strings.Builder
	cliOut = &buf
	if code := restartAfterUpgrade(nil, true); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(buf.String(), i18n.T("update.manual_restart")) {
		t.Fatalf("output = %q", buf.String())
	}
}

func TestMismatchDoesNotRestart(t *testing.T) {
	saveHooks(t)
	useConfigDir(t)
	if err := writeGatewayRun(GatewayRun{Kind: kindLocal, PID: 4242, Addr: ":19991"}); err != nil {
		t.Fatal(err)
	}
	processMatchesFn = func(GatewayRun) bool { return false }
	applyRestartFn = func(RestartAction) error {
		t.Fatal("restarted a gateway that did not match")
		return nil
	}
	if code := restartAfterUpgrade(nil, true); code != 0 {
		t.Fatalf("exit %d", code)
	}
}

func TestStoppedContainerIsNotStarted(t *testing.T) {
	saveHooks(t)
	dir := useConfigDir(t)
	if err := writeGatewayRun(GatewayRun{
		Kind: kindContainer, Container: "xylem-gw-test", Image: "xylem-gateway:test",
		HostPort: 19991, DataDir: dir,
	}); err != nil {
		t.Fatal(err)
	}
	containerRunningFn = func(string) (bool, error) { return false, nil }
	applyRestartFn = func(RestartAction) error {
		t.Fatal("started a container that was not running")
		return nil
	}
	if code := restartAfterUpgrade(nil, true); code != 0 {
		t.Fatalf("exit %d", code)
	}
}

func TestProtectedContainerIsNotTouched(t *testing.T) {
	saveHooks(t)
	useConfigDir(t)
	for _, name := range []string{"xylem-gateway-gateway-1", "xylem-kq-db"} {
		if err := writeGatewayRun(GatewayRun{Kind: kindContainer, Container: name, Image: "xylem-gateway:test", HostPort: 19991, DataDir: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
		containerRunningFn = func(string) (bool, error) {
			t.Fatalf("inspected protected container %s", name)
			return true, nil
		}
		applyRestartFn = func(RestartAction) error {
			t.Fatalf("restarted protected container %s", name)
			return nil
		}
		if code := restartAfterUpgrade(nil, true); code != 0 {
			t.Fatalf("%s: exit %d", name, code)
		}
	}
}

func TestFailedInstallDoesNotRestart(t *testing.T) {
	saveHooks(t)
	useConfigDir(t)
	if err := writeGatewayRun(GatewayRun{Kind: kindLocal, PID: 4242, Addr: ":19991"}); err != nil {
		t.Fatal(err)
	}
	processMatchesFn = func(GatewayRun) bool { return true }
	installUpgradeFn = func(*releaseInfo) int { return 1 }
	applyRestartFn = func(RestartAction) error {
		t.Fatal("restarted after a failed install")
		return nil
	}
	if code := runUpgrade(&releaseInfo{TagName: "v9.9.9"}); code == 0 {
		t.Fatal("failed install returned success")
	}
}

func TestSuccessfulUpgradeRestartsFromState(t *testing.T) {
	saveHooks(t)
	useConfigDir(t)
	if err := writeGatewayRun(GatewayRun{
		Kind: kindLocal, PID: 4242, Addr: ":19991", Args: []string{"gateway", "--addr", ":19991"},
	}); err != nil {
		t.Fatal(err)
	}
	processMatchesFn = func(GatewayRun) bool { return true }
	installUpgradeFn = func(*releaseInfo) int { return 0 }
	var got RestartAction
	applyRestartFn = func(action RestartAction) error {
		got = action
		return nil
	}
	if code := runUpgrade(&releaseInfo{TagName: "v9.9.9"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if got.Kind != kindLocal || got.Run.Addr != ":19991" {
		t.Fatalf("action = %+v", got)
	}
}

func TestVersionCheckDoesNotRestart(t *testing.T) {
	saveHooks(t)
	useConfigDir(t)
	if err := writeGatewayRun(GatewayRun{Kind: kindLocal, PID: 4242, Addr: ":19991"}); err != nil {
		t.Fatal(err)
	}
	processMatchesFn = func(GatewayRun) bool { return true }
	interactiveCheck = func() bool { return false }
	installUpgradeFn = func(*releaseInfo) int {
		t.Fatal("version --check replaced the binary")
		return 1
	}
	applyRestartFn = func(RestartAction) error {
		t.Fatal("version --check restarted the gateway")
		return nil
	}
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if !strings.HasSuffix(r.URL.Path, "/releases/latest") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"tag_name":"v99.0.0","assets":[]}`))
	}))
	defer srv.Close()
	t.Setenv("XYLEM_UPDATE_API", srv.URL)
	t.Setenv("XYLEM_NO_UPDATE_CHECK", "")
	if code := RunVersion([]string{"--check"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if hits == 0 {
		t.Fatal("version --check did not ask the releases API")
	}
}

func TestPortFromAddr(t *testing.T) {
	port, err := PortFromAddr(":19991")
	if err != nil || port != 19991 {
		t.Fatalf("port=%d err=%v", port, err)
	}
	port, err = PortFromAddr("127.0.0.1:8080")
	if err != nil || port != 8080 {
		t.Fatalf("port=%d err=%v", port, err)
	}
	if _, err := PortFromAddr("not-a-port"); err == nil {
		t.Fatal("accepted an address without a port")
	}
}

func TestDefaultProcessMatchRequiresAddr(t *testing.T) {
	if defaultProcessMatches(GatewayRun{Kind: kindLocal, PID: os.Getpid(), Addr: ":19991"}) {
		t.Fatal("matched this test process")
	}
	if defaultProcessMatches(GatewayRun{Kind: kindLocal, PID: 1, Addr: ":19991"}) {
		t.Fatal("matched pid 1")
	}
}

func TestCommandLineMatchNeedsAddr(t *testing.T) {
	st := GatewayRun{Kind: kindLocal, PID: 50, Addr: ":19991"}
	if commandLineMatches("xylem serve --addr :10178", st) {
		t.Fatal("matched a different port")
	}
	if !commandLineMatches("/usr/local/bin/xylem serve --addr :19991", st) {
		t.Fatal("did not match the recorded address")
	}
	if commandLineMatches("xylem", st) {
		t.Fatal("matched without the address")
	}
}

func TestRestartLocalDoesNotSignalUnconfirmed(t *testing.T) {
	saveHooks(t)
	processMatchesFn = func(GatewayRun) bool { return false }
	err := restartLocal(GatewayRun{Kind: kindLocal, PID: os.Getpid(), Addr: ":19991"})
	if !errors.Is(err, errGatewayMismatch) {
		t.Fatalf("err = %v", err)
	}
}

func TestDefaultPortBusySeesListener(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	if port == 10178 || port == 10179 {
		t.Fatal("ephemeral port collided with a live gateway port")
	}
	busy, err := defaultPortBusy(port)
	if err != nil || !busy {
		t.Fatalf("busy=%v err=%v", busy, err)
	}
	ln.Close()
	busy, err = defaultPortBusy(port)
	if err != nil {
		t.Fatal(err)
	}
	if busy {
		t.Fatal("port still looked busy after the listener closed")
	}
}
