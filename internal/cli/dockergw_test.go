// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDockerDryRunDoesNotCallDocker(t *testing.T) {
	saveHooks(t)
	dockerCombined = func(args ...string) ([]byte, error) {
		t.Fatalf("docker %v", args)
		return nil, nil
	}
	portBusyFn = func(int) (bool, error) {
		t.Fatal("dry-run dialed a port")
		return false, nil
	}
	stageLinuxBinaryFn = func(string, *releaseInfo) (string, error) {
		t.Fatal("dry-run staged a binary")
		return "", nil
	}
	var buf strings.Builder
	cliOut = &buf
	code := StartDocker(DockerOptions{
		Port: 19991, Image: "xylem-gateway:test", DataDir: t.TempDir(),
		Name: "xylem-gw-test", DryRun: true,
	})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	out := buf.String()
	for _, want := range []string{"mode=docker", "image=xylem-gateway:test", "port=19991", "name=xylem-gw-test"} {
		if !strings.Contains(out, want) {
			t.Fatalf("plan missing %s:\n%s", want, out)
		}
	}
}

func TestDockerPortBusyDoesNotBuild(t *testing.T) {
	saveHooks(t)
	var calls []string
	lookPathDocker = func() error { return nil }
	dockerCombined = func(args ...string) ([]byte, error) {
		calls = append(calls, args[0])
		if args[0] != "info" {
			t.Fatalf("docker %v", args)
		}
		return nil, nil
	}
	portBusyFn = func(port int) (bool, error) {
		if port == 10178 || port == 10179 {
			t.Fatal("checked a live gateway port")
		}
		return port == 19991, nil
	}
	var errBuf strings.Builder
	cliErr = &errBuf
	code := StartDocker(DockerOptions{
		Port: 19991, Image: "xylem-gateway:test", DataDir: t.TempDir(), Name: "xylem-gw-test",
	})
	if code == 0 {
		t.Fatal("busy port was accepted")
	}
	if !strings.Contains(errBuf.String(), "19991") {
		t.Fatalf("error = %q", errBuf.String())
	}
	for _, call := range calls {
		if call == "build" || call == "run" || call == "stop" || call == "rm" || call == "kill" {
			t.Fatalf("docker mutated something: %v", calls)
		}
	}
}

func TestDockerExistingNameDoesNotBuild(t *testing.T) {
	saveHooks(t)
	lookPathDocker = func() error { return nil }
	portBusyFn = func(port int) (bool, error) {
		if port == 10178 || port == 10179 {
			t.Fatal("checked a live gateway port")
		}
		return false, nil
	}
	dockerCombined = func(args ...string) ([]byte, error) {
		switch args[0] {
		case "info":
			return nil, nil
		case "ps":
			return []byte("xylem-gw-test\n"), nil
		default:
			t.Fatalf("docker %v", args)
			return nil, nil
		}
	}
	code := StartDocker(DockerOptions{
		Port: 19991, Image: "xylem-gateway:test", DataDir: t.TempDir(), Name: "xylem-gw-test",
	})
	if code == 0 {
		t.Fatal("existing container name was accepted")
	}
}

func TestDockerProtectedName(t *testing.T) {
	saveHooks(t)
	dockerCombined = func(args ...string) ([]byte, error) {
		t.Fatalf("docker %v", args)
		return nil, nil
	}
	for _, name := range []string{"xylem-gateway-gateway-1", "xylem-gateway-surrealdb-1", "xylem-kq-db"} {
		if code := StartDocker(DockerOptions{
			Port: 19991, Image: "xylem-gateway:test", DataDir: t.TempDir(), Name: name, DryRun: true,
		}); code == 0 {
			t.Fatalf("accepted protected name %s", name)
		}
	}
}

func TestDockerCombinedRefusesProtected(t *testing.T) {
	for _, name := range []string{"xylem-gateway-gateway-1", "xylem-gateway-surrealdb-1", "xylem-kq-db"} {
		for _, sub := range []string{"stop", "rm", "kill"} {
			if _, err := defaultDockerCombined(sub, name); err == nil {
				t.Fatalf("%s %s was allowed", sub, name)
			}
		}
	}
}

func TestDockerStartWritesStateWithoutMutatingOthers(t *testing.T) {
	saveHooks(t)
	cfg := useConfigDir(t)
	data := t.TempDir()
	lookPathDocker = func() error { return nil }
	portBusyFn = func(port int) (bool, error) {
		if port == 10178 || port == 10179 {
			t.Fatal("checked a live gateway port")
		}
		return false, nil
	}
	var dockerfile string
	var runArgs []string
	stageLinuxBinaryFn = func(dir string, rel *releaseInfo) (string, error) {
		path := filepath.Join(dir, "xylem")
		return path, os.WriteFile(path, []byte("bin"), 0o755)
	}
	dockerCombined = func(args ...string) ([]byte, error) {
		switch args[0] {
		case "info", "ps":
			return nil, nil
		case "build":
			body, err := os.ReadFile(filepath.Join(args[len(args)-1], "Dockerfile"))
			if err != nil {
				t.Fatal(err)
			}
			dockerfile = string(body)
			return nil, nil
		case "run":
			runArgs = append([]string(nil), args...)
			return nil, nil
		default:
			t.Fatalf("docker %v", args)
			return nil, nil
		}
	}
	code := StartDocker(DockerOptions{
		Port: 19991, Image: "xylem-gateway:test", DataDir: data, Name: "xylem-gw-test",
	})
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if dockerfile != gatewayDockerfile {
		t.Fatalf("Dockerfile = %q", dockerfile)
	}
	joined := strings.Join(runArgs, "\n")
	for _, want := range []string{
		"--name\nxylem-gw-test",
		"--restart\nunless-stopped",
		"--label\nxylem.gateway=1",
		"-e\nHOME=/home/xylem",
		"-e\nXYLEM_CONFIG_DIR=/home/xylem/.xylem",
		"-p\n19991:10178",
		"-v\n" + data + ":/home/xylem/.xylem",
		"--user\n",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("run args missing %q:\n%s", want, joined)
		}
	}
	if runArgs[len(runArgs)-1] != "xylem-gateway:test" {
		t.Fatalf("image arg = %s", runArgs[len(runArgs)-1])
	}
	// Match whole arguments. "unless-stopped" contains the letters stop
	// and is the restart policy, not a docker stop.
	banned := map[string]bool{
		"stop": true, "rm": true, "kill": true,
		"xylem-gateway-gateway-1":   true,
		"xylem-gateway-surrealdb-1": true,
		"xylem-kq-db":               true,
	}
	for _, arg := range runArgs {
		if banned[arg] {
			t.Fatalf("run args contain %s:\n%s", arg, joined)
		}
	}
	body, err := os.ReadFile(filepath.Join(cfg, gatewayRunFile))
	if err != nil {
		t.Fatal(err)
	}
	var st GatewayRun
	if err := json.Unmarshal(body, &st); err != nil {
		t.Fatal(err)
	}
	if st.Kind != kindContainer || st.Container != "xylem-gw-test" || st.HostPort != 19991 || st.DataDir != data {
		t.Fatalf("state = %+v", st)
	}
	uid, ok := hostDockerUser()
	if !ok || st.User != uid {
		t.Fatalf("user = %q, host = %q ok=%v", st.User, uid, ok)
	}
}

func TestRecreateOnlyNamedContainer(t *testing.T) {
	saveHooks(t)
	dir := useConfigDir(t)
	stageLinuxBinaryFn = func(binDir string, rel *releaseInfo) (string, error) {
		path := filepath.Join(binDir, "xylem")
		return path, os.WriteFile(path, []byte("bin"), 0o755)
	}
	var ops [][]string
	dockerCombined = func(args ...string) ([]byte, error) {
		ops = append(ops, append([]string(nil), args...))
		for _, arg := range args {
			if isProtectedContainer(arg) {
				t.Fatalf("protected name in %v", args)
			}
		}
		if args[0] == "inspect" {
			if strings.Contains(args[2], "Labels") {
				return []byte("1\n"), nil
			}
			return []byte("true\n"), nil
		}
		return nil, nil
	}
	st := GatewayRun{
		Kind: kindContainer, Container: "xylem-gw-test", Image: "xylem-gateway:test",
		HostPort: 19991, DataDir: dir, User: "1000:1000",
	}
	if err := recreateContainer(st, nil); err != nil {
		t.Fatal(err)
	}
	var verbs []string
	for _, op := range ops {
		verbs = append(verbs, op[0])
		if (op[0] == "stop" || op[0] == "rm") && (len(op) != 2 || op[1] != "xylem-gw-test") {
			t.Fatalf("unexpected %v", op)
		}
	}
	got := strings.Join(verbs, ",")
	if !strings.Contains(got, "build") || !strings.Contains(got, "stop") || !strings.Contains(got, "rm") || !strings.Contains(got, "run") {
		t.Fatalf("verbs = %s", got)
	}
	stopAt := strings.Index(got, "stop")
	buildAt := strings.Index(got, "build")
	if buildAt < 0 || stopAt < buildAt {
		t.Fatalf("build must happen before stop: %s", got)
	}
}

func TestRecreateLeavesUnlabeledContainer(t *testing.T) {
	saveHooks(t)
	dockerCombined = func(args ...string) ([]byte, error) {
		if args[0] == "stop" || args[0] == "rm" || args[0] == "kill" || args[0] == "run" || args[0] == "build" {
			t.Fatalf("mutated on label mismatch: %v", args)
		}
		if args[0] == "inspect" && strings.Contains(args[2], "Labels") {
			return []byte("<no value>\n"), nil
		}
		if args[0] == "inspect" {
			return []byte("true\n"), nil
		}
		t.Fatalf("docker %v", args)
		return nil, nil
	}
	err := recreateContainer(GatewayRun{
		Kind: kindContainer, Container: "xylem-gw-test", Image: "xylem-gateway:test",
		HostPort: 19991, DataDir: t.TempDir(), User: "1:1",
	}, nil)
	if err == nil {
		t.Fatal("unlabeled container was recreated")
	}
}

func TestDownloadLinuxBinaryVerifiesChecksum(t *testing.T) {
	archive := fakeRelease(t)
	sum := sha256.Sum256(archive)
	digest := hex.EncodeToString(sum[:])
	asset := "xylem_linux_amd64.tar.gz"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/checksums.txt":
			_, _ = w.Write([]byte(digest + "  " + asset + "\n"))
		case "/" + asset:
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	path, err := downloadVerifiedBinary(dir, asset, srv.URL+"/"+asset, srv.URL+"/checksums.txt")
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "xylem" || len(body) == 0 {
		t.Fatalf("binary = %s (%d bytes)", path, len(body))
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/checksums.txt":
			_, _ = w.Write([]byte(digest + "  " + asset + "\n"))
		case "/" + asset:
			tampered := append([]byte(nil), archive...)
			tampered[len(tampered)/2] ^= 0xff
			_, _ = w.Write(tampered)
		default:
			http.NotFound(w, r)
		}
	}))
	defer bad.Close()
	empty := t.TempDir()
	if _, err := downloadVerifiedBinary(empty, asset, bad.URL+"/"+asset, bad.URL+"/checksums.txt"); err == nil {
		t.Fatal("tampered linux archive accepted")
	}
	if _, statErr := os.Stat(filepath.Join(empty, "xylem")); !os.IsNotExist(statErr) {
		t.Fatal("tampered archive was written")
	}
}

func TestLinuxAssetURLs(t *testing.T) {
	rel := &releaseInfo{
		TagName: "v9.9.9",
		Assets: []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		}{
			{Name: "xylem_linux_arm64.tar.gz", URL: "https://example.invalid/linux"},
			{Name: "checksums.txt", URL: "https://example.invalid/sums"},
		},
	}
	archive, sums, asset, err := linuxAssetURLs(rel, "arm64")
	if err != nil {
		t.Fatal(err)
	}
	if archive != "https://example.invalid/linux" || sums != "https://example.invalid/sums" || asset != "xylem_linux_arm64.tar.gz" {
		t.Fatalf("urls = %s %s %s", archive, sums, asset)
	}
	t.Setenv("XYLEM_BASE_URL", "https://example.invalid/release")
	archive, sums, asset, err = linuxAssetURLs(nil, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if archive != "https://example.invalid/release/xylem_linux_amd64.tar.gz" || sums != "https://example.invalid/release/checksums.txt" {
		t.Fatalf("base urls = %s %s", archive, sums)
	}
}
