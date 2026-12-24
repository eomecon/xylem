// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeLocalRun(t *testing.T, st GatewayRun) {
	t.Helper()
	if err := writeGatewayRun(st); err != nil {
		t.Fatal(err)
	}
}

func TestStopReloadRestartRefuseMismatchedRecord(t *testing.T) {
	saveHooks(t)
	dir := useConfigDir(t)
	writeLocalRun(t, GatewayRun{Kind: kindLocal, PID: unusedPID(t), Addr: "127.0.0.1:19991"})
	processMatchesFn = func(GatewayRun) bool { return false }
	signaled := 0
	signalStopFn = func(int) error {
		signaled++
		return nil
	}
	signalReloadFn = func(int) error {
		signaled++
		return nil
	}

	if err := StopRecordedGateway(); err == nil {
		t.Fatal("stop should refuse a mismatched record")
	}
	if runtime.GOOS != "windows" {
		if err := ReloadRecordedGateway(); err == nil {
			t.Fatal("reload should refuse a mismatched record")
		}
	}
	if err := RestartRecordedGateway(""); err == nil {
		t.Fatal("restart should refuse a mismatched record")
	}
	if signaled != 0 {
		t.Fatalf("signaled %d times", signaled)
	}
	if _, err := os.Stat(filepath.Join(dir, gatewayRunFile)); err != nil {
		t.Fatal("mismatched stop must leave the state file")
	}
}

func TestStartRefusesWhenRecordedGatewayRunning(t *testing.T) {
	saveHooks(t)
	useConfigDir(t)
	writeLocalRun(t, GatewayRun{Kind: kindLocal, PID: os.Getpid(), Addr: "127.0.0.1:19992"})
	processMatchesFn = func(GatewayRun) bool { return true }
	portBusyFn = func(int) (bool, error) { return false, nil }
	spawnGatewayFn = func(string, string) (int, error) {
		t.Fatal("start spawned a second gateway")
		return 0, nil
	}
	err := StartBackgroundGateway("127.0.0.1:19992")
	if err == nil || (!strings.Contains(err.Error(), "已在运行") && !strings.Contains(err.Error(), "already running")) {
		t.Fatalf("err = %v", err)
	}
}

func TestRestartRefusesWhenGatewayIsNotRunning(t *testing.T) {
	saveHooks(t)
	useConfigDir(t)
	started := false
	spawnGatewayFn = func(string, string) (int, error) {
		started = true
		return 0, nil
	}
	if err := RestartRecordedGateway(""); err == nil {
		t.Fatal("restart should fail when nothing is recorded")
	}
	if started {
		t.Fatal("restart started a gateway that was not running")
	}
}

func TestReloadUnsupportedOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows only")
	}
	saveHooks(t)
	useConfigDir(t)
	err := ReloadRecordedGateway()
	if err == nil || !strings.Contains(err.Error(), "restart") {
		t.Fatalf("err = %v", err)
	}
}

func TestStopRemovesStateAfterConfirmedProcess(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("listen helper is checked on linux")
	}
	saveHooks(t)
	dir := useConfigDir(t)
	port := freeLoopbackPort(t)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	pid, err := spawnHelper(addr, filepath.Join(dir, gatewayLogFile))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stopHelper(pid) })
	writeLocalRun(t, GatewayRun{Kind: kindLocal, PID: pid, Addr: addr})
	processMatchesFn = func(st GatewayRun) bool { return st.PID == pid && st.Addr == addr }
	var buf strings.Builder
	cliOut = &buf
	if err := StopRecordedGateway(); err != nil {
		t.Fatal(err)
	}
	if processStillAlive(pid) {
		t.Fatal("recorded process is still alive")
	}
	if _, err := os.Stat(filepath.Join(dir, gatewayRunFile)); !os.IsNotExist(err) {
		t.Fatal("state file still present")
	}
	if !strings.Contains(buf.String(), fmt.Sprintf("%d", pid)) {
		t.Fatalf("output = %q", buf.String())
	}
}
