// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"fmt"
	"os"

	"github.com/eomecon/xylem/internal/i18n"
)

// BiliOptions carries the flags the command layer parsed. They are defined on
// the cobra command rather than here so the root's persistent --lang keeps
// working; the action argument stays this package's business.
type BiliOptions struct {
	DryRun     bool
	Purge      bool
	Own        bool
	GatewayURL string
	Window     int
}

// RunBili implements `xylem bili [status|deploy|stop]`. status is the default.
// The subcommand is read-only except for deploy and stop, and neither of them
// ever names the shared 8787 daemon: deploy reuses it when it is already
// running, and stop only touches the xylem-owned service.
func RunBili(args []string, opts BiliOptions) int {
	action := "status"
	if len(args) > 0 {
		action = args[0]
		args = args[1:]
	}
	if len(args) > 0 {
		fmt.Fprintln(cliErr, i18n.Tf("bili.unknown_action", args[0]))
		return 2
	}
	switch action {
	case "status":
		return RunBiliStatus(opts.GatewayURL)
	case "deploy":
		return RunBiliDeploy(BiliDeployOptions{DryRun: opts.DryRun, Own: opts.Own, GatewayURL: opts.GatewayURL, Window: opts.Window})
	case "stop":
		return RunBiliStop(BiliStopOptions{Purge: opts.Purge, DryRun: opts.DryRun})
	default:
		fmt.Fprintln(cliErr, i18n.Tf("bili.unknown_action", action))
		return 2
	}
}

// biliPortState is one origin's answer for the two-line report.
type biliPortState struct {
	origin  string
	version string
	up      bool
}

// RunBiliStatus implements `xylem bili [status]`: it only reports what is
// deployed. Nothing is started, stopped, or written.
//
// Both ports are probed every time, because reuse-first routing means `mode:
// reuse` alone hides a running own instance. The mode/origin/version triple
// stays first for scripts that parse it; the shared/own lines and the routing
// line follow it.
func RunBiliStatus(gatewayURL string) int {
	st := ProbeCompress()
	shared := probeBiliPort(biliReuseOrigin)
	own := probeBiliPort(biliOwnOrigin)

	fmt.Fprintln(cliOut, i18n.Tf("bili.status.mode", st.Mode))
	fmt.Fprintln(cliOut, i18n.Tf("bili.status.origin", orUnknown(st.Origin)))
	fmt.Fprintln(cliOut, i18n.Tf("bili.status.version", orUnknown(st.Version)))
	fmt.Fprintln(cliOut, i18n.Tf("bili.status.shared", portStateText(shared)))
	fmt.Fprintln(cliOut, i18n.Tf("bili.status.own", portStateText(own)))
	fmt.Fprintln(cliOut, i18n.Tf("bili.status.routing", routingText(st)))
	printBiliWindowStatus(gatewayURL)
	if st.Mode == compressModeAbsent && st.RuntimeHint != "" {
		fmt.Fprintln(cliOut, i18n.Tf("bili.status.hint", st.RuntimeHint))
	}
	return 0
}

// probeBiliPort is BiliProbe with the origin it asked, so the report keeps
// both answers instead of collapsing them into one mode.
func probeBiliPort(origin string) biliPortState {
	v, ok := BiliProbe(origin, 0)
	return biliPortState{origin: origin, version: v, up: ok}
}

func portStateText(p biliPortState) string {
	if !p.up {
		return i18n.T("bili.status.absent")
	}
	return i18n.Tf("bili.status.up", orUnknown(p.version))
}

// routingText says which origin an agent would actually be sent through. Reuse
// wins by design; own is only chosen when the shared daemon is down.
func routingText(st CompressStatus) string {
	switch st.Mode {
	case compressModeReuse:
		return i18n.Tf("bili.status.routing_reuse", st.Origin)
	case compressModeOwn:
		return i18n.Tf("bili.status.routing_own", st.Origin)
	default:
		return i18n.T("bili.status.routing_direct")
	}
}

// printBiliWindowStatus reports the window declaration on the owned config.
// The line only appears once a config exists: before a deploy there is nothing
// to declare it in, and a permanent "not declared" would be noise.
func printBiliWindowStatus(gatewayURL string) {
	cfgPath := BiliConfigPath()
	if _, err := os.Stat(cfgPath); err != nil {
		return
	}
	origin := UpstreamOrigin(gatewayURL)
	if origin == "" {
		origin = defaultBiliGatewayURL
	}
	if ctx := DeclaredModelWindow(cfgPath, origin, AutoAlias); ctx > 0 {
		fmt.Fprintln(cliOut, i18n.Tf("bili.status.window", origin, AutoAlias, ctx))
		return
	}
	fmt.Fprintln(cliOut, i18n.Tf("bili.status.window_missing", origin, AutoAlias))
}

func orUnknown(v string) string {
	if v == "" {
		return i18n.T("bili.status.unknown")
	}
	return v
}
