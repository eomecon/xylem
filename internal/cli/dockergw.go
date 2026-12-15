// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/eomecon/xylem/internal/core"
	"github.com/eomecon/xylem/internal/i18n"
	"github.com/eomecon/xylem/internal/release"
)

// Docker startup lives here and only here. The install scripts call
// `xylem docker` instead of building an image themselves.
//
// The container listens on 10178. The host port, data directory, image tag,
// and uid:gid are the same contract the install script documented: the server
// root (XYLEM_HOME) is mounted at /home/xylem/.xylem, the client root stays
// outside it, and the image is built locally from a Linux binary and never
// pushed.
// A Linux host copies its own binary. Any other host downloads the matching
// Linux release archive and checks checksums.txt before the image is built.

const (
	containerListenPort  = 10178
	DefaultContainerName = "xylem-gateway"
	gatewayLabelKey      = "xylem.gateway"
	gatewayDockerfile    = `FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY xylem /usr/local/bin/xylem
RUN chmod 0755 /usr/local/bin/xylem
ENTRYPOINT ["xylem"]
CMD ["serve", "--addr", ":10178"]
`
)

var (
	imageNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_./:@-]{0,200}$`)
	containerRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,200}$`)
)

// DockerOptions is the host side of `xylem docker`.
type DockerOptions struct {
	Port    int
	Image   string
	DataDir string
	Name    string
	DryRun  bool
	Release *releaseInfo
}

var (
	dockerCombined     = defaultDockerCombined
	stageLinuxBinaryFn = defaultStageLinuxBinary
	lookPathDocker     = func() error {
		_, err := exec.LookPath("docker")
		return err
	}
)

func DefaultDockerPort() int {
	v := strings.TrimSpace(os.Getenv("XYLEM_PORT"))
	if v == "" {
		return containerListenPort
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > 65535 {
		return 0
	}
	return n
}

func DefaultDockerImage() string {
	if v := strings.TrimSpace(os.Getenv("XYLEM_IMAGE")); v != "" {
		return v
	}
	return "xylem-gateway:stable"
}

// DefaultDataDir is the server root the container mounts: the manifest's
// XYLEM_HOME (or XYLEM_SERVER_DIR), falling back to the legacy ~/.xylem.
func DefaultDataDir() string {
	return core.ServerDir()
}

func defaultDockerCombined(args ...string) ([]byte, error) {
	for _, arg := range args {
		if isProtectedContainer(arg) {
			return nil, errors.New(i18n.Tf("docker.protected", arg))
		}
	}
	if len(args) == 0 {
		return nil, errors.New("docker")
	}
	cmd := exec.Command("docker", args...)
	return cmd.CombinedOutput()
}

func normalizeDockerOptions(opts DockerOptions) (DockerOptions, error) {
	if opts.Port == 0 {
		opts.Port = DefaultDockerPort()
	}
	if opts.Image == "" {
		opts.Image = DefaultDockerImage()
	}
	if opts.Name == "" {
		opts.Name = DefaultContainerName
	}
	if opts.DataDir == "" {
		opts.DataDir = DefaultDataDir()
	}
	if opts.Port < 1 || opts.Port > 65535 {
		return opts, errors.New(i18n.T("docker.bad_port"))
	}
	if !imageNameRE.MatchString(opts.Image) {
		return opts, errors.New(i18n.T("docker.bad_image"))
	}
	if !containerRE.MatchString(opts.Name) || isProtectedContainer(opts.Name) {
		if isProtectedContainer(opts.Name) {
			return opts, errors.New(i18n.Tf("docker.protected", opts.Name))
		}
		return opts, errors.New(i18n.T("docker.bad_name"))
	}
	if opts.DataDir == "" || strings.ContainsAny(opts.DataDir, "\r\n") || strings.HasPrefix(opts.DataDir, "-") {
		return opts, errors.New(i18n.T("docker.bad_data"))
	}
	return opts, nil
}

func hostDockerUser() (string, bool) {
	uid := os.Getuid()
	gid := os.Getgid()
	if uid < 0 || gid < 0 {
		return "", false
	}
	return strconv.Itoa(uid) + ":" + strconv.Itoa(gid), true
}

func gatewayRunFromOptions(opts DockerOptions, user string) GatewayRun {
	return GatewayRun{
		Kind:      kindContainer,
		Container: opts.Name,
		Image:     opts.Image,
		HostPort:  opts.Port,
		DataDir:   opts.DataDir,
		User:      user,
	}
}

// StartDocker builds the local image and starts one container.
// Dry-run prints the plan and returns before docker, download, or a port dial.
// A busy port or an existing container name exits without stopping anything.
func StartDocker(opts DockerOptions) int {
	opts, err := normalizeDockerOptions(opts)
	if err != nil {
		fmt.Fprintln(cliErr, err.Error())
		return 1
	}
	user, hasUser := hostDockerUser()
	if opts.DryRun {
		shown := "-"
		if hasUser {
			shown = user
		}
		fmt.Fprintf(cliOut, "mode=docker\nimage=%s\nport=%d\ndata=%s\nname=%s\nuser=%s\n",
			opts.Image, opts.Port, opts.DataDir, opts.Name, shown)
		return 0
	}
	if err := lookPathDocker(); err != nil {
		fmt.Fprintln(cliErr, i18n.T("docker.no_docker"))
		return 1
	}
	if _, err := dockerCombined("info"); err != nil {
		fmt.Fprintln(cliErr, i18n.T("docker.daemon"))
		return 1
	}
	busy, err := portBusyFn(opts.Port)
	if err != nil {
		fmt.Fprintln(cliErr, err.Error())
		return 1
	}
	if busy {
		fmt.Fprintln(cliErr, i18n.Tf("gateway.port_busy", opts.Port))
		return 1
	}
	names, err := containerNames()
	if err != nil {
		fmt.Fprintln(cliErr, i18n.T("docker.list_failed"))
		return 1
	}
	for _, name := range names {
		if name == opts.Name {
			fmt.Fprintln(cliErr, i18n.Tf("docker.name_exists", opts.Name))
			return 1
		}
	}
	if err := buildImage(opts.Image, opts.Release); err != nil {
		fmt.Fprintln(cliErr, i18n.T("docker.build_failed"))
		return 1
	}
	if !hasUser {
		fmt.Fprintln(cliOut, i18n.T("docker.windows_user"))
	}
	if err := os.MkdirAll(opts.DataDir, 0o755); err != nil {
		fmt.Fprintln(cliErr, err.Error())
		return 1
	}
	st := gatewayRunFromOptions(opts, user)
	fmt.Fprintln(cliOut, i18n.Tf("docker.starting", opts.Name, opts.Port, opts.DataDir))
	if err := runContainer(st); err != nil {
		fmt.Fprintln(cliErr, i18n.T("docker.run_failed"))
		return 1
	}
	if err := writeGatewayRun(st); err != nil {
		fmt.Fprintln(cliErr, i18n.Tf("gateway.state_failed", err))
		return 1
	}
	fmt.Fprintln(cliOut, i18n.Tf("docker.ready", opts.Port))
	fmt.Fprintln(cliOut, i18n.Tf("docker.image_local", opts.Image))
	fmt.Fprintln(cliOut, i18n.Tf("docker.logs", opts.Name))
	return 0
}

func containerNames() ([]string, error) {
	out, err := dockerCombined("ps", "-a", "--format", "{{.Names}}")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			names = append(names, line)
		}
	}
	return names, nil
}

func defaultContainerRunning(name string) (bool, error) {
	if name == "" || isProtectedContainer(name) {
		return false, errGatewayMismatch
	}
	out, err := dockerCombined("inspect", "--format", "{{.State.Running}}", name)
	if err != nil {
		return false, nil
	}
	return strings.TrimSpace(string(out)) == "true", nil
}

func containerLabel(name string) (string, error) {
	if name == "" || isProtectedContainer(name) {
		return "", errGatewayMismatch
	}
	out, err := dockerCombined("inspect", "--format", `{{index .Config.Labels "xylem.gateway"}}`, name)
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(out))
	if value == "" || value == "<no value>" {
		return "", nil
	}
	return value, nil
}

// recreateContainer rebuilds the local image and replaces only the recorded
// container. The mount, host port, and user come from the state file.
// A container without this CLI's label is left alone.
func recreateContainer(st GatewayRun, rel *releaseInfo) error {
	if st.Container == "" || isProtectedContainer(st.Container) {
		return errGatewayMismatch
	}
	if st.HostPort < 1 || st.HostPort > 65535 || st.DataDir == "" || st.Image == "" {
		return errGatewayMismatch
	}
	running, err := containerRunningFn(st.Container)
	if err != nil || !running {
		return errGatewayNotRunning
	}
	label, err := containerLabel(st.Container)
	if err != nil || label != "1" {
		return errGatewayMismatch
	}
	if err := buildImage(st.Image, rel); err != nil {
		return err
	}
	if _, err := dockerCombined("stop", st.Container); err != nil {
		return fmt.Errorf("stop %s: %w", st.Container, err)
	}
	if _, err := dockerCombined("rm", st.Container); err != nil {
		return fmt.Errorf("rm %s: %w", st.Container, err)
	}
	if err := runContainer(st); err != nil {
		return err
	}
	return writeGatewayRun(st)
}

func runContainer(st GatewayRun) error {
	args, err := dockerRunArgs(st)
	if err != nil {
		return err
	}
	out, err := dockerCombined(args...)
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if detail == "" {
			return errors.New(i18n.T("docker.run_failed"))
		}
		return fmt.Errorf("%s", detail)
	}
	return nil
}

func dockerRunArgs(st GatewayRun) ([]string, error) {
	if isProtectedContainer(st.Container) {
		return nil, errors.New(i18n.Tf("docker.protected", st.Container))
	}
	if st.HostPort < 1 || st.HostPort > 65535 {
		return nil, errors.New(i18n.T("docker.bad_port"))
	}
	if !imageNameRE.MatchString(st.Image) {
		return nil, errors.New(i18n.T("docker.bad_image"))
	}
	if st.DataDir == "" || strings.HasPrefix(st.DataDir, "-") {
		return nil, errors.New(i18n.T("docker.bad_data"))
	}
	args := []string{
		"run", "-d",
		"--name", st.Container,
		"--restart", "unless-stopped",
		"--label", gatewayLabelKey + "=1",
		"-e", "HOME=/home/xylem",
		"-e", "XYLEM_HOME=/home/xylem/.xylem",
		"-e", "XYLEM_CLIENT_DIR=/home/xylem/client",
		"-p", fmt.Sprintf("%d:%d", st.HostPort, containerListenPort),
		"-v", st.DataDir + ":/home/xylem/.xylem",
	}
	if st.User != "" {
		if strings.HasPrefix(st.User, "-") || strings.ContainsAny(st.User, " \t\r\n") {
			return nil, errors.New(i18n.T("docker.bad_user"))
		}
		args = append(args, "--user", st.User)
	}
	args = append(args, st.Image)
	return args, nil
}

func buildImage(image string, rel *releaseInfo) error {
	if !imageNameRE.MatchString(image) {
		return errors.New(i18n.T("docker.bad_image"))
	}
	ctx, err := os.MkdirTemp("", "xylem-docker-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(ctx)
	if _, err := stageLinuxBinaryFn(ctx, rel); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(ctx, "Dockerfile"), []byte(gatewayDockerfile), 0o644); err != nil {
		return err
	}
	out, err := dockerCombined("build", "-t", image, ctx)
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if detail == "" {
			return errors.New(i18n.T("docker.build_failed"))
		}
		return fmt.Errorf("%s", detail)
	}
	return nil
}

func defaultStageLinuxBinary(dir string, rel *releaseInfo) (string, error) {
	if runtime.GOOS == "linux" {
		// The file on disk is the binary to run. After an upgrade that file
		// is already the new one, even though this process still has the old
		// version string compiled in.
		return copyExecutable(dir)
	}
	return downloadLinuxBinary(dir, rel)
}

func copyExecutable(dir string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	body, err := os.ReadFile(exe)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(dir, "xylem")
	if err := os.WriteFile(dest, body, 0o755); err != nil {
		return "", err
	}
	return dest, nil
}

func downloadLinuxBinary(dir string, rel *releaseInfo) (string, error) {
	archiveURL, sumsURL, asset, err := linuxAssetURLs(rel, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	return downloadVerifiedBinary(dir, asset, archiveURL, sumsURL)
}

func linuxAssetURLs(rel *releaseInfo, arch string) (archiveURL, sumsURL, asset string, err error) {
	asset = "xylem_linux_" + arch + ".tar.gz"
	if rel != nil {
		for _, item := range rel.Assets {
			switch item.Name {
			case asset:
				archiveURL = item.URL
			case "checksums.txt":
				sumsURL = item.URL
			}
		}
	}
	if archiveURL != "" && sumsURL != "" {
		return archiveURL, sumsURL, asset, nil
	}
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("XYLEM_BASE_URL")), "/")
	if base == "" {
		ver := strings.TrimPrefix(strings.TrimSpace(Version()), "v")
		if ver == "" || ver[0] < '0' || ver[0] > '9' {
			return "", "", asset, fmt.Errorf("need XYLEM_BASE_URL or a release to download %s", asset)
		}
		base = "https://github.com/eomecon/xylem/releases/download/v" + ver
	}
	return base + "/" + asset, base + "/checksums.txt", asset, nil
}

func downloadVerifiedBinary(dir, asset, archiveURL, sumsURL string) (string, error) {
	sumsBody, err := downloadAsset(sumsURL)
	if err != nil {
		return "", err
	}
	sums := release.ParseChecksums(sumsBody)
	archive, err := downloadAsset(archiveURL)
	if err != nil {
		return "", err
	}
	if err := release.VerifyBytes(sums, asset, archive); err != nil {
		return "", err
	}
	binary, err := extractXylem(bytes.NewReader(archive))
	if err != nil {
		return "", err
	}
	dest := filepath.Join(dir, "xylem")
	if err := os.WriteFile(dest, binary, 0o755); err != nil {
		return "", err
	}
	return dest, nil
}
