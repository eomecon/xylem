// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/eomecon/xylem/internal/fsx"
	"github.com/eomecon/xylem/internal/i18n"
)

// Deployment of the xylem-owned billion-context instance.
//
// The shared user-zone daemon on 8787 is never touched: deploy only probes it
// and reports a reuse. When it is absent, one dedicated instance is started on
// 18790 under its own config file, so neither the port nor the settings of the
// shared daemon can be affected. Platform glue (systemd user unit, launchd
// plist, or a manual hint on Windows) lives in bili_unit_*.go; this file has no
// runtime.GOOS branch.

const (
	biliServiceName = "xylem-bili"
	biliOwnPort     = 18790

	biliOwnConfigJSON = `{
  "host": "127.0.0.1",
  "port": 18790,
  "mitm": {
    "domains": []
  },
  "network": {
    "allowPrivateHttpProviders": true
  },
  "providers": {}
}
`
)

// runCmdFn runs one service-manager command. It is a variable so tests can
// record the command set instead of touching systemd or launchd.
var runCmdFn = func(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return string(out), err
}

// BiliDeployOptions is the input of `xylem bili deploy`.
type BiliDeployOptions struct {
	DryRun bool
	// Own skips the shared-instance probe and always drives the xylem-owned
	// service. It is the escape hatch for a machine that already runs the
	// shared daemon but wants the dedicated window/config anyway.
	Own bool
	// GatewayURL is the gateway the agents will use; its origin becomes the
	// providers key in the bili config. Empty means the loopback default.
	GatewayURL string
	// Window is an explicit context window for the declaration. It skips the
	// /v1/models probe and the local model table, which is the escape hatch
	// when neither of them knows the routed model.
	Window int
}

// defaultBiliGatewayURL is what `xylem tui` and `xylem setup` also default to.
const defaultBiliGatewayURL = "http://127.0.0.1:10178"

func (o BiliDeployOptions) gatewayURL() string {
	if strings.TrimSpace(o.GatewayURL) != "" {
		return o.GatewayURL
	}
	return defaultBiliGatewayURL
}

// BiliStopOptions is the input of `xylem bili stop`.
type BiliStopOptions struct {
	Purge  bool
	DryRun bool
}

// BiliConfigPath is the dedicated config file. billion-context resolves the
// bare name given to `-c` to <configDir>/xylem.json, so this follows the tool's
// own rule (XDG_CONFIG_HOME, else ~/.config) rather than xylem's client root.
func BiliConfigPath() string {
	dir := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if dir == "" {
		dir = filepath.Join(homeDir(), ".config")
	}
	return filepath.Join(dir, "billion-context", "xylem.json")
}

// ensureBiliConfig writes the dedicated config only when the file does not
// exist yet. An existing file is left byte-for-byte untouched: it may carry
// hand-tuned provider pins that a redeploy must not reset.
func ensureBiliConfig() (path string, created bool, err error) {
	path = BiliConfigPath()
	if _, statErr := os.Stat(path); statErr == nil {
		return path, false, nil
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return path, false, statErr
	}
	if err := fsx.WriteFileAtomic(path, []byte(biliOwnConfigJSON), 0o600); err != nil {
		return path, false, err
	}
	return path, true, nil
}

// biliExecutable resolves the bili binary to an absolute path for ExecStart:
// the service manager runs with a different working directory than this shell.
func biliExecutable() (string, error) {
	p, err := lookPathFn("bili")
	if err != nil {
		return "", errors.New(biliHintNoBili)
	}
	if abs, absErr := filepath.Abs(p); absErr == nil {
		p = abs
	}
	return p, nil
}

// biliServicePathEnv builds the PATH the unit hands to bili. The unit has to
// stand on its own: it is started by the service manager, not by the shell
// that ran `xylem bili deploy`, so inheriting the caller's PATH would bake in
// whatever nvm/go-venv/conda layout happened to be active and go stale on the
// next version switch. Only the node and bili directories matter, plus the
// standard system locations as a floor.
func biliServicePathEnv() string {
	var dirs []string
	seen := map[string]bool{}
	add := func(p string) {
		if p == "" {
			return
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if !seen[p] {
			seen[p] = true
			dirs = append(dirs, p)
		}
	}
	for _, name := range []string{"node", "bili"} {
		if p, err := lookPathFn(name); err == nil {
			add(filepath.Dir(p))
		}
	}
	for _, d := range biliServiceFallbackPath {
		add(d)
	}
	return strings.Join(dirs, string(os.PathListSeparator))
}

// biliServiceFallbackPath is the fixed floor for the unit's PATH. It is not
// read from the environment: see biliServicePathEnv.
var biliServiceFallbackPath = []string{"/usr/local/bin", "/usr/bin", "/bin"}

// printCmd renders one command line for a dry-run preview.
func printCmd(name string, args ...string) {
	fmt.Fprintln(cliOut, "$ "+strings.Join(append([]string{name}, args...), " "))
}

// waitBiliOwn polls the owned origin until it answers or the budget runs out.
// A freshly started Node process needs a moment before it listens, so the
// first probe failing is expected rather than an error.
func waitBiliOwn(budget time.Duration) (string, bool) {
	deadline := time.Now().Add(budget)
	for {
		if v, ok := BiliProbe(biliOwnOrigin, 500*time.Millisecond); ok {
			return v, true
		}
		if time.Now().After(deadline) {
			return "", false
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// RunBiliDeploy is the CLI entry point; it prints the error and maps it to an
// exit code.
func RunBiliDeploy(opts BiliDeployOptions) int {
	if err := deployBili(opts); err != nil {
		fmt.Fprintln(cliErr, err)
		return 1
	}
	return 0
}

// waitBiliOwnFn is waitBiliOwn behind a variable so tests do not spend the
// real 5s budget waiting for a proxy that will never appear.
var waitBiliOwnFn = waitBiliOwn

// deployBili is the testable half: probe, reuse when possible, otherwise write
// the dedicated config and hand off to the platform service manager.
func deployBili(opts BiliDeployOptions) error {
	st := ProbeCompress()
	if !opts.Own {
		switch st.Mode {
		case compressModeReuse:
			// The shared daemon is already serving; pointing agents at it costs
			// nothing and a second Node process would only duplicate work.
			// --own overrides this on purpose.
			fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.reuse", st.Origin))
			return nil
		case compressModeOwn:
			fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.running", st.Origin, orUnknown(st.Version)))
			return nil
		}
	}

	if !st.RuntimeOK {
		if st.RuntimeHint != "" {
			return errors.New(st.RuntimeHint)
		}
		return errors.New(biliHintNoBili)
	}

	if opts.DryRun {
		fmt.Fprintln(cliOut, i18n.T("bili.deploy.dryrun"))
		fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.summary", BiliConfigPath(), biliOwnPort, biliServiceName))
		fmt.Fprint(cliOut, biliOwnConfigJSON)
		fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.window_dryrun", UpstreamOrigin(opts.gatewayURL()), AutoAlias))
		if opts.Window > 0 {
			fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.window_override", opts.Window))
		}
		return installBiliService(true)
	}

	cfgPath, created, err := ensureBiliConfig()
	if err != nil {
		return err
	}
	if created {
		fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.config_written", cfgPath))
	} else {
		fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.config_kept", cfgPath))
	}

	// Only the owned instance gets a window declaration: the shared 8787
	// daemon's config belongs to whoever started it.
	declareGatewayWindow(cfgPath, opts.gatewayURL(), opts.Window)

	fmt.Fprintln(cliOut, i18n.T("bili.deploy.starting"))
	if err := installBiliService(false); err != nil {
		return err
	}
	version, ok := waitBiliOwnFn(5 * time.Second)
	if !ok {
		return fmt.Errorf(i18n.T("bili.deploy.not_ready"), biliOwnOrigin)
	}
	fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.ready", biliOwnOrigin, orUnknown(version)))
	return nil
}

// RunBiliStop is the CLI entry point for `xylem bili stop`.
func RunBiliStop(opts BiliStopOptions) int {
	if err := stopBili(opts); err != nil {
		fmt.Fprintln(cliErr, err)
		return 1
	}
	return 0
}

// stopBili only ever targets the xylem-owned service. The shared daemon is
// someone else's process and is not named here on purpose.
func stopBili(opts BiliStopOptions) error {
	if err := stopBiliService(opts.Purge, opts.DryRun); err != nil {
		return err
	}
	if opts.DryRun {
		return nil
	}
	fmt.Fprintln(cliOut, i18n.T("bili.stop.done"))
	if opts.Purge {
		fmt.Fprintln(cliOut, i18n.Tf("bili.stop.purged", BiliConfigPath()))
	}
	return nil
}
