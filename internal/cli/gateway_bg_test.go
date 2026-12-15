// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/eomecon/xylem/internal/i18n"
)

func TestMain(m *testing.M) {
	if os.Getenv("XYLEM_GATEWAY_HELPER") == "listen" {
		runGatewayTestHelper()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runGatewayTestHelper() {
	addr := os.Getenv("XYLEM_GATEWAY_HELPER_ADDR")
	if strings.Contains(addr, ":10178") || strings.Contains(addr, ":10179") {
		fmt.Fprintln(os.Stderr, "refusing live gateway port")
		os.Exit(2)
	}
	fmt.Printf("listening %d\n", os.Getpid())
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer ln.Close()
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGTERM, syscall.SIGINT)
	<-ch
}

var (
	helperMu   sync.Mutex
	helperCmds = map[int]*exec.Cmd{}
)

func rememberHelper(cmd *exec.Cmd) {
	helperMu.Lock()
	helperCmds[cmd.Process.Pid] = cmd
	helperMu.Unlock()
}

func stopHelper(pid int) {
	helperMu.Lock()
	cmd := helperCmds[pid]
	delete(helperCmds, pid)
	helperMu.Unlock()
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		_, _ = cmd.Process.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
}

func spawnHelper(addr, logPath string) (int, error) {
	if strings.Contains(addr, ":10178") || strings.Contains(addr, ":10179") {
		return 0, errors.New("refusing live gateway port")
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(),
		"XYLEM_GATEWAY_HELPER=listen",
		"XYLEM_GATEWAY_HELPER_ADDR="+addr,
	)
	cmd.Stdin = nil
	cmd.Stdout = f
	cmd.Stderr = f
	if err := cmd.Start(); err != nil {
		f.Close()
		return 0, err
	}
	f.Close()
	rememberHelper(cmd)
	return cmd.Process.Pid, nil
}

func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if port == 10178 || port == 10179 {
		t.Fatal("ephemeral port collided with a live gateway")
	}
	return port
}

func unusedPID(t *testing.T) int {
	t.Helper()
	for pid := 1 << 22; pid < (1<<22)+2000; pid++ {
		if pid == 1 || pid == os.Getpid() {
			continue
		}
		if !processStillAlive(pid) {
			return pid
		}
	}
	t.Fatal("no unused pid")
	return 0
}

func refuseDocker(t *testing.T) {
	t.Helper()
	dockerCombined = func(args ...string) ([]byte, error) {
		t.Fatalf("docker %v", args)
		return nil, nil
	}
}

func TestBackgroundGatewayRecordsListener(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("listen socket ownership is checked on linux")
	}
	saveHooks(t)
	dir := useConfigDir(t)
	port := freeLoopbackPort(t)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	var child int
	spawnGatewayFn = func(gotAddr, logPath string) (int, error) {
		if gotAddr != addr {
			t.Fatalf("addr = %s", gotAddr)
		}
		pid, err := spawnHelper(gotAddr, logPath)
		child = pid
		return pid, err
	}
	t.Cleanup(func() {
		if child > 1 {
			stopHelper(child)
		}
	})
	refuseDocker(t)
	var buf strings.Builder
	cliOut = &buf
	if err := StartBackgroundGateway(addr); err != nil {
		t.Fatal(err)
	}
	if child <= 1 || child == os.Getpid() {
		t.Fatalf("child pid %d", child)
	}
	body, err := os.ReadFile(filepath.Join(dir, gatewayRunFile))
	if err != nil {
		t.Fatal(err)
	}
	var st GatewayRun
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatal(err)
	}
	if st.Kind != kindLocal || st.PID != child || st.Addr != addr || st.PID == os.Getpid() {
		t.Fatalf("state = %+v parent %d", st, os.Getpid())
	}
	if len(st.Args) != 3 || st.Args[0] != "serve" || st.Args[1] != "--addr" || st.Args[2] != addr {
		t.Fatalf("args = %v", st.Args)
	}
	owned, supported := listeningSocketOwned(st.PID, port)
	if !supported || !owned {
		t.Fatalf("owned=%v supported=%v pid=%d", owned, supported, st.PID)
	}
	if !processStillAlive(st.PID) {
		t.Fatal("listener exited before the parent returned")
	}
	out := buf.String()
	for _, want := range []string{strconv.Itoa(port), "pid: " + strconv.Itoa(st.PID), filepath.Join(dir, gatewayLogFile)} {
		if !strings.Contains(out, want) {
			t.Fatalf("output %q missing %s", out, want)
		}
	}
	logBody, err := os.ReadFile(filepath.Join(dir, gatewayLogFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logBody), fmt.Sprintf("listening %d", child)) {
		t.Fatalf("log = %q", logBody)
	}
	info, err := os.Stat(filepath.Join(dir, gatewayLogFile))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o", info.Mode().Perm())
	}
}

func TestBackgroundGatewayBusyPort(t *testing.T) {
	saveHooks(t)
	dir := useConfigDir(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	if port == 10178 || port == 10179 {
		t.Fatal("ephemeral port collided with a live gateway")
	}
	spawnGatewayFn = func(string, string) (int, error) {
		t.Fatal("spawned while the port was busy")
		return 0, nil
	}
	refuseDocker(t)
	err = StartBackgroundGateway(fmt.Sprintf("127.0.0.1:%d", port))
	if err == nil || !strings.Contains(err.Error(), strconv.Itoa(port)) {
		t.Fatalf("err = %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, gatewayRunFile)); !os.IsNotExist(statErr) {
		t.Fatal("state file written while the port was busy")
	}
	conn, dialErr := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
	if dialErr != nil {
		t.Fatal(dialErr)
	}
	conn.Close()
}

func TestBackgroundGatewayStopsChildThatNeverListens(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sleep helper is unix")
	}
	saveHooks(t)
	dir := useConfigDir(t)
	port := freeLoopbackPort(t)
	gatewayReadyTimeout = 300 * time.Millisecond
	var sleepPID int
	spawnGatewayFn = func(addr, _ string) (int, error) {
		if strings.Contains(addr, ":10178") || strings.Contains(addr, ":10179") {
			t.Fatal("refusing live gateway port")
		}
		cmd := exec.Command("/bin/sleep", "30")
		if err := cmd.Start(); err != nil {
			return 0, err
		}
		sleepPID = cmd.Process.Pid
		rememberHelper(cmd)
		return sleepPID, nil
	}
	t.Cleanup(func() {
		if sleepPID > 1 {
			stopHelper(sleepPID)
		}
	})
	refuseDocker(t)
	err := StartBackgroundGateway(fmt.Sprintf("127.0.0.1:%d", port))
	if err == nil || !strings.Contains(err.Error(), strconv.Itoa(port)) {
		t.Fatalf("err = %v", err)
	}
	if processStillAlive(sleepPID) {
		t.Fatal("child that never listened was left running")
	}
	if _, statErr := os.Stat(filepath.Join(dir, gatewayRunFile)); !os.IsNotExist(statErr) {
		t.Fatal("state file written for a process that never listened")
	}
}

func TestBackgroundGatewayChildExitWritesNoState(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell helper is unix")
	}
	saveHooks(t)
	dir := useConfigDir(t)
	port := freeLoopbackPort(t)
	script := filepath.Join(t.TempDir(), "xylem-fake")
	argsFile := filepath.Join(t.TempDir(), "args")
	body := "#!/bin/sh\nprintf '%s\\n' \"$*\" > \"$XYLEM_TEST_ARGS\"\nexit 0\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XYLEM_TEST_ARGS", argsFile)
	gatewayExecutableFn = func() (string, error) { return script, nil }
	spawnGatewayFn = defaultSpawnGateway
	refuseDocker(t)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	err := StartBackgroundGateway(addr)
	if err == nil || !strings.Contains(err.Error(), gatewayLogFile) {
		t.Fatalf("err = %v", err)
	}
	got, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	want := "serve --addr " + addr
	if strings.TrimSpace(string(got)) != want {
		t.Fatalf("args = %q", got)
	}
	if _, statErr := os.Stat(filepath.Join(dir, gatewayRunFile)); !os.IsNotExist(statErr) {
		t.Fatal("state file written after the child exited")
	}
}

func TestBackgroundGatewayRejectsOwnPID(t *testing.T) {
	saveHooks(t)
	useConfigDir(t)
	portBusyFn = func(port int) (bool, error) {
		if port == 10178 || port == 10179 {
			t.Fatal("checked a live gateway port")
		}
		return false, nil
	}
	spawnGatewayFn = func(string, string) (int, error) {
		return os.Getpid(), nil
	}
	if err := StartBackgroundGateway(":19991"); err == nil {
		t.Fatal("accepted the parent pid")
	}
}

func TestGatewayLogFollowsConfigDir(t *testing.T) {
	saveHooks(t)
	configDir := t.TempDir()
	homeDir := t.TempDir()
	t.Setenv("XYLEM_CONFIG_DIR", configDir)
	t.Setenv("XYLEM_HOME", homeDir)
	t.Setenv("XYLEM_CLIENT_DIR", "")
	portBusyFn = func(port int) (bool, error) {
		if port == 10178 || port == 10179 {
			t.Fatal("checked a live gateway port")
		}
		return false, nil
	}
	var got string
	spawnGatewayFn = func(addr, logPath string) (int, error) {
		got = logPath
		return 0, errors.New("stop")
	}
	if err := StartBackgroundGateway(":19991"); err == nil || !strings.Contains(err.Error(), "stop") {
		t.Fatalf("err = %v", err)
	}
	if got != filepath.Join(configDir, gatewayLogFile) {
		t.Fatalf("log = %s", got)
	}
	// Without XYLEM_CONFIG_DIR the log belongs to the client root, not to the
	// server data directory: XYLEM_HOME must not pull it back.
	t.Setenv("XYLEM_CONFIG_DIR", "")
	t.Setenv("HOME", homeDir)
	got = ""
	if err := StartBackgroundGateway(":19992"); err == nil {
		t.Fatal("spawn error was ignored")
	}
	want := filepath.Join(homeDir, ".xylem", "tui", gatewayLogFile)
	if got != want {
		t.Fatalf("client log = %s, want %s", got, want)
	}
}

func TestRestartLocalStartsBackgroundListener(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("listen socket ownership is checked on linux")
	}
	saveHooks(t)
	dir := useConfigDir(t)
	port := freeLoopbackPort(t)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	oldPID := unusedPID(t)
	st := GatewayRun{
		Kind: kindLocal, PID: oldPID, Addr: addr,
		Args: []string{"gateway", "--addr", addr},
	}
	if err := writeGatewayRun(st); err != nil {
		t.Fatal(err)
	}
	processMatchesFn = func(got GatewayRun) bool {
		return got.PID == oldPID && got.Addr == addr
	}
	refuseDocker(t)
	var child int
	spawnGatewayFn = func(gotAddr, logPath string) (int, error) {
		pid, err := spawnHelper(gotAddr, logPath)
		child = pid
		return pid, err
	}
	t.Cleanup(func() {
		if child > 1 {
			stopHelper(child)
		}
	})
	var buf strings.Builder
	cliOut = &buf
	if err := restartLocal(st); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, gatewayRunFile))
	if err != nil {
		t.Fatal(err)
	}
	var got GatewayRun
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.PID != child || got.PID == oldPID || got.PID == os.Getpid() || got.PID <= 1 {
		t.Fatalf("pid=%d child=%d old=%d parent=%d", got.PID, child, oldPID, os.Getpid())
	}
	owned, supported := listeningSocketOwned(got.PID, port)
	if !supported || !owned {
		t.Fatalf("owned=%v supported=%v", owned, supported)
	}
	out := buf.String()
	if !strings.Contains(out, "pid: "+strconv.Itoa(got.PID)) || !strings.Contains(out, filepath.Join(dir, gatewayLogFile)) {
		t.Fatalf("output = %q", out)
	}
}

func TestListenSocketOwnedByThisProcess(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("listen socket ownership is checked on linux")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	if port == 10178 || port == 10179 {
		t.Fatal("ephemeral port collided with a live gateway")
	}
	owned, supported := listeningSocketOwned(os.Getpid(), port)
	if !supported || !owned {
		t.Fatalf("owned=%v supported=%v", owned, supported)
	}
	other := unusedPID(t)
	owned, supported = listeningSocketOwned(other, port)
	if !supported || owned {
		t.Fatalf("unrelated pid owned=%v supported=%v", owned, supported)
	}
}

func TestZombieIsNotAlive(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("zombie state is read from /proc")
	}
	cmd := exec.Command("/bin/sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for processStillAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if processStillAlive(pid) {
		t.Fatal("zombie looked alive")
	}
}

func TestGatewayHelpSaysBackground(t *testing.T) {
	prev := i18n.Lang()
	t.Cleanup(func() { i18n.SetLang(prev) })
	if !i18n.SetLang("zh") {
		t.Fatal("zh")
	}
	if !strings.Contains(i18n.T("cmd.gateway.short"), "后台") {
		t.Fatal(i18n.T("cmd.gateway.short"))
	}
	if !strings.Contains(i18n.T("cmd.serve.short"), "前台") {
		t.Fatal(i18n.T("cmd.serve.short"))
	}
	if !i18n.SetLang("en") {
		t.Fatal("en")
	}
	if !strings.Contains(i18n.T("cmd.gateway.short"), "background") {
		t.Fatal(i18n.T("cmd.gateway.short"))
	}
	if !strings.Contains(i18n.T("cmd.serve.short"), "foreground") {
		t.Fatal(i18n.T("cmd.serve.short"))
	}
}

func TestInstallScriptsCallBackgroundGateway(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", ".."))
	sh, err := os.ReadFile(filepath.Join(root, "scripts/install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(sh)
	if strings.Contains(text, `exec "$install_dir/xylem" gateway`) {
		t.Fatal("install.sh still replaces itself with xylem gateway")
	}
	if !strings.Contains(text, `"$install_dir/xylem" gateway --addr`) {
		t.Fatal("install.sh does not call xylem gateway")
	}
	ps1, err := os.ReadFile(filepath.Join(root, "scripts/install.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	ps := string(ps1)
	if !strings.Contains(ps, `gateway --addr ":$Port"`) {
		t.Fatal("install.ps1 does not call xylem gateway")
	}
	if strings.Contains(ps, "foreground") {
		t.Fatal("install.ps1 still describes a foreground gateway")
	}
}
