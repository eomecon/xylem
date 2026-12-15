// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eomecon/xylem/internal/i18n"
	"github.com/eomecon/xylem/internal/version"
)

func pinVersion(t *testing.T, v string) {
	t.Helper()
	prev := version.Version
	version.Version = v
	t.Cleanup(func() { version.Version = prev })
}

// holdGatewaySideEffects fails the test if an upgrade reaches a real process,
// a real container, a port probe, or a binary download.
func holdGatewaySideEffects(t *testing.T) (out, errOut *strings.Builder) {
	t.Helper()
	saveHooks(t)
	out, errOut = &strings.Builder{}, &strings.Builder{}
	cliOut = out
	cliErr = errOut
	dockerCombined = func(args ...string) ([]byte, error) {
		t.Fatalf("docker %v", args)
		return nil, nil
	}
	spawnGatewayFn = func(string, string) (int, error) {
		t.Fatal("spawned a gateway")
		return 0, nil
	}
	stageLinuxBinaryFn = func(string, *releaseInfo) (string, error) {
		t.Fatal("staged a linux binary")
		return "", nil
	}
	portBusyFn = func(port int) (bool, error) {
		t.Fatalf("probed port %d", port)
		return false, nil
	}
	installUpgradeFn = func(*releaseInfo) int {
		t.Fatal("replaced the binary")
		return 1
	}
	applyRestartFn = func(RestartAction) error {
		t.Fatal("restarted a gateway")
		return nil
	}
	containerRunningFn = func(name string) (bool, error) {
		t.Fatalf("inspected container %s", name)
		return false, nil
	}
	processMatchesFn = func(GatewayRun) bool {
		t.Fatal("inspected a process")
		return false
	}
	return out, errOut
}

func scriptedReleases(t *testing.T, tags map[string]string) *[]string {
	t.Helper()
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if strings.Contains(r.URL.Path, "do-not-download") || strings.HasSuffix(r.URL.Path, ".tar.gz") {
			http.Error(w, "download refused", http.StatusForbidden)
			return
		}
		tag, ok := tags[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"tag_name":%q,"assets":[{"name":"xylem_linux_amd64.tar.gz","browser_download_url":"http://%s/do-not-download.tar.gz"},{"name":"checksums.txt","browser_download_url":"http://%s/do-not-download-checksums.txt"}]}`, tag, r.Host, r.Host)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("XYLEM_UPDATE_API", srv.URL)
	return &paths
}

func TestUpgradeAlreadyCurrentDoesNotRestart(t *testing.T) {
	out, _ := holdGatewaySideEffects(t)
	pinVersion(t, "2.10.2")
	useConfigDir(t)
	if err := writeGatewayRun(GatewayRun{Kind: kindLocal, PID: 4242, Addr: ":19991"}); err != nil {
		t.Fatal(err)
	}
	paths := scriptedReleases(t, map[string]string{
		"/repos/eomecon/xylem/releases/latest": "v2.10.2",
	})
	if code := RunUpgrade(nil); code != 0 {
		t.Fatalf("exit %d\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), i18n.T("update.up_to_date")) {
		t.Fatalf("output = %q", out.String())
	}
	if strings.Contains(out.String(), i18n.T("update.manual_restart")) || strings.Contains(out.String(), i18n.T("update.manual_restart_current")) {
		t.Fatalf("already-current update talked about a restart: %q", out.String())
	}
	if len(*paths) != 1 || (*paths)[0] != "/repos/eomecon/xylem/releases/latest" {
		t.Fatalf("paths = %v", *paths)
	}
}

func TestUpgradeGatewayRestartsCurrentBinary(t *testing.T) {
	out, _ := holdGatewaySideEffects(t)
	pinVersion(t, "2.10.2")
	useConfigDir(t)
	if err := writeGatewayRun(GatewayRun{
		Kind: kindLocal, PID: 4242, Addr: ":19991", Args: []string{"gateway", "--addr", ":19991"},
	}); err != nil {
		t.Fatal(err)
	}
	processMatchesFn = func(got GatewayRun) bool { return got.PID == 4242 && got.Addr == ":19991" }
	var got RestartAction
	applyRestartFn = func(action RestartAction) error {
		got = action
		return nil
	}
	paths := scriptedReleases(t, map[string]string{
		"/repos/eomecon/xylem/releases/latest": "v2.10.2",
	})
	if code := RunUpgrade([]string{"gateway"}); code != 0 {
		t.Fatalf("exit %d\n%s", code, out.String())
	}
	if got.Kind != kindLocal || got.Run.Addr != ":19991" {
		t.Fatalf("action = %+v", got)
	}
	if !strings.Contains(out.String(), i18n.Tf("update.restarted_local_current", ":19991")) {
		t.Fatalf("output = %q", out.String())
	}
	if strings.Contains(out.String(), i18n.T("update.restarted_local")) && !strings.Contains(out.String(), i18n.T("update.restarted_local_current")) {
		t.Fatal("used the new-binary restart message")
	}
	if len(*paths) != 1 {
		t.Fatalf("paths = %v", *paths)
	}
}

func TestUpgradeGatewayVersionOrderAndCurrentRestart(t *testing.T) {
	for _, args := range [][]string{
		{"gateway", "v2.10.2"},
		{"2.10.2", "gateway"},
		{"v2.10.2", "gateway"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, errOut := holdGatewaySideEffects(t)
			pinVersion(t, "2.10.2")
			useConfigDir(t)
			if err := writeGatewayRun(GatewayRun{Kind: kindLocal, PID: 4242, Addr: ":19991"}); err != nil {
				t.Fatal(err)
			}
			processMatchesFn = func(GatewayRun) bool { return true }
			applyRestartFn = func(RestartAction) error { return nil }
			paths := scriptedReleases(t, map[string]string{})
			if code := RunUpgrade(args); code != 0 {
				t.Fatalf("exit %d\nout=%s\nerr=%s", code, out.String(), errOut.String())
			}
			if len(*paths) != 0 {
				t.Fatalf("current target contacted the network: %v", *paths)
			}
			if !strings.Contains(out.String(), i18n.Tf("update.restarted_local_current", ":19991")) {
				t.Fatalf("output = %q", out.String())
			}
		})
	}
}

func TestUpgradeRefusesOlderVersion(t *testing.T) {
	for _, args := range [][]string{{"1.0.0"}, {"gateway", "v1.0.0"}, {"v1.0.0", "gateway"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			_, errOut := holdGatewaySideEffects(t)
			pinVersion(t, "2.10.2")
			useConfigDir(t)
			if err := writeGatewayRun(GatewayRun{Kind: kindLocal, PID: 4242, Addr: ":19991"}); err != nil {
				t.Fatal(err)
			}
			paths := scriptedReleases(t, map[string]string{
				"/repos/eomecon/xylem/releases/latest":      "v9.9.9",
				"/repos/eomecon/xylem/releases/tags/v1.0.0": "v1.0.0",
			})
			if code := RunUpgrade(args); code == 0 {
				t.Fatal("older version was accepted")
			}
			if !strings.Contains(errOut.String(), i18n.Tf("update.older_refused", "1.0.0", "2.10.2")) {
				t.Fatalf("err = %q", errOut.String())
			}
			if len(*paths) != 0 {
				t.Fatalf("older version contacted the network: %v", *paths)
			}
		})
	}
}

func TestUpgradeNewerVersionDownloadsThenRestarts(t *testing.T) {
	for _, args := range [][]string{{"2.10.2"}, {"v2.10.2"}, {"gateway", "v2.10.2"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, errOut := holdGatewaySideEffects(t)
			pinVersion(t, "2.0.0")
			useConfigDir(t)
			if err := writeGatewayRun(GatewayRun{Kind: kindLocal, PID: 4242, Addr: ":19991"}); err != nil {
				t.Fatal(err)
			}
			processMatchesFn = func(GatewayRun) bool { return true }
			installed := 0
			installUpgradeFn = func(rel *releaseInfo) int {
				installed++
				if rel == nil || compareVersions(rel.TagName, "2.10.2") != 0 {
					t.Fatalf("release = %+v", rel)
				}
				return 0
			}
			applyRestartFn = func(action RestartAction) error {
				if action.Kind != kindLocal {
					t.Fatalf("action = %+v", action)
				}
				return nil
			}
			paths := scriptedReleases(t, map[string]string{
				"/repos/eomecon/xylem/releases/tags/v2.10.2": "v2.10.2",
			})
			if code := RunUpgrade(args); code != 0 {
				t.Fatalf("exit %d\nout=%s\nerr=%s", code, out.String(), errOut.String())
			}
			if installed != 1 {
				t.Fatalf("install calls = %d", installed)
			}
			if !strings.Contains(out.String(), i18n.Tf("update.restarted_local", ":19991")) {
				t.Fatalf("output = %q", out.String())
			}
			if len(*paths) != 1 || (*paths)[0] != "/repos/eomecon/xylem/releases/tags/v2.10.2" {
				t.Fatalf("paths = %v", *paths)
			}
		})
	}
}

func TestUpgradeLatestRestartsOnlyAfterReplace(t *testing.T) {
	out, _ := holdGatewaySideEffects(t)
	pinVersion(t, "2.0.0")
	useConfigDir(t)
	if err := writeGatewayRun(GatewayRun{Kind: kindLocal, PID: 4242, Addr: ":19991"}); err != nil {
		t.Fatal(err)
	}
	processMatchesFn = func(GatewayRun) bool { return true }
	installed := 0
	installUpgradeFn = func(*releaseInfo) int {
		installed++
		return 0
	}
	applyRestartFn = func(action RestartAction) error {
		if action.Kind != kindLocal || action.Run.Addr != ":19991" {
			t.Fatalf("action = %+v", action)
		}
		return nil
	}
	paths := scriptedReleases(t, map[string]string{
		"/repos/eomecon/xylem/releases/latest": "v2.10.2",
	})
	if code := RunUpgrade(nil); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if installed != 1 {
		t.Fatalf("install calls = %d", installed)
	}
	if !strings.Contains(out.String(), i18n.Tf("update.restarted_local", ":19991")) {
		t.Fatalf("output = %q", out.String())
	}
	if len(*paths) != 1 || strings.Contains(strings.Join(*paths, " "), "do-not-download") {
		t.Fatalf("paths = %v", *paths)
	}
}

func TestUpgradeGatewayWithoutStateDoesNotStart(t *testing.T) {
	out, _ := holdGatewaySideEffects(t)
	pinVersion(t, "2.10.2")
	useConfigDir(t)
	paths := scriptedReleases(t, map[string]string{
		"/repos/eomecon/xylem/releases/latest": "v2.10.2",
	})
	if code := RunUpgrade([]string{"gateway"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out.String(), i18n.T("update.manual_restart_current")) {
		t.Fatalf("output = %q", out.String())
	}
	if len(*paths) != 1 {
		t.Fatalf("paths = %v", *paths)
	}
}

func TestUpgradeGatewaySkipsUnconfirmedAndProtected(t *testing.T) {
	t.Run("command line", func(t *testing.T) {
		out, _ := holdGatewaySideEffects(t)
		pinVersion(t, "2.10.2")
		useConfigDir(t)
		if err := writeGatewayRun(GatewayRun{Kind: kindLocal, PID: 4242, Addr: ":19991"}); err != nil {
			t.Fatal(err)
		}
		processMatchesFn = func(GatewayRun) bool { return false }
		paths := scriptedReleases(t, map[string]string{})
		if code := RunUpgrade([]string{"gateway", "2.10.2"}); code != 0 {
			t.Fatalf("exit %d", code)
		}
		if !strings.Contains(out.String(), i18n.T("update.manual_restart_current")) {
			t.Fatalf("output = %q", out.String())
		}
		if len(*paths) != 0 {
			t.Fatalf("paths = %v", *paths)
		}
	})
	for _, name := range []string{"xylem-gateway-gateway-1", "xylem-gateway-surrealdb-1", "xylem-kq-db"} {
		t.Run(name, func(t *testing.T) {
			out, _ := holdGatewaySideEffects(t)
			pinVersion(t, "2.0.0")
			useConfigDir(t)
			if err := writeGatewayRun(GatewayRun{
				Kind: kindContainer, Container: name, Image: "xylem-gateway:test",
				HostPort: 19991, DataDir: t.TempDir(),
			}); err != nil {
				t.Fatal(err)
			}
			installed := 0
			installUpgradeFn = func(*releaseInfo) int {
				installed++
				return 0
			}
			paths := scriptedReleases(t, map[string]string{
				"/repos/eomecon/xylem/releases/tags/v2.10.2": "v2.10.2",
			})
			if code := RunUpgrade([]string{"v2.10.2", "gateway"}); code != 0 {
				t.Fatalf("exit %d\n%s", code, out.String())
			}
			if installed != 1 {
				t.Fatalf("install calls = %d", installed)
			}
			if !strings.Contains(out.String(), i18n.T("update.manual_restart")) {
				t.Fatalf("output = %q", out.String())
			}
			if len(*paths) != 1 {
				t.Fatalf("paths = %v", *paths)
			}
		})
	}
}

func TestUpgradeStoppedContainerIsNotStarted(t *testing.T) {
	out, _ := holdGatewaySideEffects(t)
	pinVersion(t, "2.10.2")
	dir := useConfigDir(t)
	if err := writeGatewayRun(GatewayRun{
		Kind: kindContainer, Container: "xylem-gw-test", Image: "xylem-gateway:test",
		HostPort: 19991, DataDir: dir,
	}); err != nil {
		t.Fatal(err)
	}
	containerRunningFn = func(string) (bool, error) { return false, nil }
	if code := RunUpgrade([]string{"gateway", "v2.10.2"}); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out.String(), i18n.T("update.manual_restart_current")) {
		t.Fatalf("output = %q", out.String())
	}
}

func TestUpgradeGatewayRestartsRecordedContainer(t *testing.T) {
	out, _ := holdGatewaySideEffects(t)
	pinVersion(t, "2.10.2")
	dir := useConfigDir(t)
	if err := writeGatewayRun(GatewayRun{
		Kind: kindContainer, Container: "xylem-gw-test", Image: "xylem-gateway:test",
		HostPort: 19991, DataDir: dir, User: "1000:1000",
	}); err != nil {
		t.Fatal(err)
	}
	containerRunningFn = func(name string) (bool, error) { return name == "xylem-gw-test", nil }
	var got RestartAction
	applyRestartFn = func(action RestartAction) error {
		got = action
		return nil
	}
	paths := scriptedReleases(t, map[string]string{
		"/repos/eomecon/xylem/releases/latest": "v2.10.2",
	})
	if code := RunUpgrade([]string{"gateway"}); code != 0 {
		t.Fatalf("exit %d\n%s", code, out.String())
	}
	if got.Kind != kindContainer || got.Run.Container != "xylem-gw-test" || got.Run.User != "1000:1000" {
		t.Fatalf("action = %+v", got)
	}
	if !strings.Contains(out.String(), i18n.Tf("update.restarted_container_current", "xylem-gw-test")) {
		t.Fatalf("output = %q", out.String())
	}
	if len(*paths) != 1 || strings.Contains(strings.Join(*paths, " "), "do-not-download") {
		t.Fatalf("paths = %v", *paths)
	}
}

func TestUpgradeUnknownArgs(t *testing.T) {
	for _, args := range [][]string{
		{"latest"},
		{"2.10"},
		{"2.10.2-rc1"},
		{"2.10.2.1"},
		{"gateway", "gateway"},
		{"v2.10.2", "2.10.3"},
		{"V2.10.2"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			_, errOut := holdGatewaySideEffects(t)
			paths := scriptedReleases(t, map[string]string{
				"/repos/eomecon/xylem/releases/latest": "v9.9.9",
			})
			if code := RunUpgrade(args); code == 0 {
				t.Fatal("unknown arguments succeeded")
			}
			if !strings.Contains(errOut.String(), i18n.T("update.bad_args")[:1]) && errOut.Len() == 0 {
				t.Fatal("no error text")
			}
			if !strings.Contains(errOut.String(), args[len(args)-1]) && !strings.Contains(errOut.String(), args[0]) {
				t.Fatalf("err = %q", errOut.String())
			}
			if len(*paths) != 0 {
				t.Fatalf("unknown arguments contacted the network: %v", *paths)
			}
		})
	}
}

func TestUpgradeMismatchedTagDoesNotInstall(t *testing.T) {
	_, errOut := holdGatewaySideEffects(t)
	pinVersion(t, "2.0.0")
	useConfigDir(t)
	paths := scriptedReleases(t, map[string]string{
		"/repos/eomecon/xylem/releases/tags/v2.10.2": "v9.9.9",
	})
	if code := RunUpgrade([]string{"2.10.2"}); code == 0 {
		t.Fatal("mismatched tag was installed")
	}
	if errOut.Len() == 0 {
		t.Fatal("no error")
	}
	if len(*paths) != 1 {
		t.Fatalf("paths = %v", *paths)
	}
}

func TestUpgradeFailedInstallDoesNotRestartGatewayFlag(t *testing.T) {
	holdGatewaySideEffects(t)
	pinVersion(t, "2.0.0")
	useConfigDir(t)
	if err := writeGatewayRun(GatewayRun{Kind: kindLocal, PID: 4242, Addr: ":19991"}); err != nil {
		t.Fatal(err)
	}
	processMatchesFn = func(GatewayRun) bool { return true }
	installUpgradeFn = func(*releaseInfo) int { return 1 }
	scriptedReleases(t, map[string]string{
		"/repos/eomecon/xylem/releases/tags/v2.10.2": "v2.10.2",
	})
	if code := RunUpgrade([]string{"gateway", "v2.10.2"}); code == 0 {
		t.Fatal("failed install returned success")
	}
}

func TestInstallScriptUpdateDryRun(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", ".."))
	sh := filepath.Join(root, "scripts", "install.sh")
	body, err := os.ReadFile(sh)
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if !strings.Contains(text, `"$install_dir/xylem" update gateway`) {
		t.Fatal("install.sh does not run xylem update gateway")
	}
	if strings.Contains(text, "docker stop") || strings.Contains(text, "docker rm") {
		t.Fatal("install.sh stops or removes containers")
	}
	psBody, err := os.ReadFile(filepath.Join(root, "scripts", "install.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	ps := string(psBody)
	if !strings.Contains(ps, "update gateway") {
		t.Fatal("install.ps1 does not run xylem update gateway")
	}
	if strings.Contains(ps, "docker stop") || strings.Contains(ps, "docker rm") {
		t.Fatal("install.ps1 stops or removes containers")
	}

	cases := []struct {
		args []string
		want []string
		code int
	}{
		{nil, []string{"mode=cli", "将只安装 CLI"}, 0},
		{[]string{"update"}, []string{"mode=update", "version=latest", "xylem update gateway"}, 0},
		{[]string{"update", "v2.10.2"}, []string{"mode=update", "version=2.10.2", "xylem update gateway"}, 0},
		{[]string{"v2.10.2", "update"}, []string{"mode=update", "version=2.10.2"}, 0},
		{[]string{"update", "gateway"}, []string{"mode=update"}, 0},
		{[]string{"gateway", "update"}, []string{"mode=update"}, 0},
		{[]string{"gateway"}, []string{"mode=gateway"}, 0},
		{[]string{"docker"}, []string{"mode=docker"}, 0},
		{[]string{"gateway", "docker"}, []string{"mode=docker"}, 0},
		{[]string{"update", "docker"}, []string{"update 与 docker 不能一起用"}, 1},
	}
	for _, tc := range cases {
		name := "cli"
		if len(tc.args) > 0 {
			name = strings.Join(tc.args, " ")
		}
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command("sh", append([]string{sh}, tc.args...)...)
			cmd.Env = append(os.Environ(), "XYLEM_INSTALL_DRY_RUN=1")
			out, err := cmd.CombinedOutput()
			if tc.code == 0 && err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if tc.code != 0 && err == nil {
				t.Fatalf("exit 0\n%s", out)
			}
			for _, want := range tc.want {
				if !strings.Contains(string(out), want) {
					t.Fatalf("missing %q\n%s", want, out)
				}
			}
		})
	}

	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Log("pwsh is not installed; install.ps1 was checked from source")
		return
	}
	ps1 := filepath.Join(root, "scripts", "install.ps1")
	for _, tc := range cases {
		name := "ps1 cli"
		if len(tc.args) > 0 {
			name = "ps1 " + strings.Join(tc.args, " ")
		}
		t.Run(name, func(t *testing.T) {
			argv := append([]string{"-NoProfile", "-File", ps1}, tc.args...)
			cmd := exec.Command(pwsh, argv...)
			cmd.Env = append(os.Environ(), "XYLEM_INSTALL_DRY_RUN=1")
			out, err := cmd.CombinedOutput()
			if tc.code == 0 && err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if tc.code != 0 && err == nil {
				t.Fatalf("exit 0\n%s", out)
			}
			for _, want := range tc.want {
				if !strings.Contains(string(out), want) {
					t.Fatalf("missing %q\n%s", want, out)
				}
			}
		})
	}
}
