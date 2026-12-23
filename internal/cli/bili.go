// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"fmt"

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
		return RunBiliStatus()
	case "deploy":
		return RunBiliDeploy(BiliDeployOptions{DryRun: opts.DryRun, Own: opts.Own, GatewayURL: opts.GatewayURL, Window: opts.Window})
	case "stop":
		return RunBiliStop(BiliStopOptions{Purge: opts.Purge, DryRun: opts.DryRun})
	default:
		fmt.Fprintln(cliErr, i18n.Tf("bili.unknown_action", action))
		return 2
	}
}

// RunBiliStatus implements `xylem bili [status]`: it only reports which
// billion-context instance the agents would go through. Nothing is started,
// stopped, or written.
func RunBiliStatus() int {
	st := ProbeCompress()
	fmt.Fprintln(cliOut, i18n.Tf("bili.status.mode", st.Mode))
	fmt.Fprintln(cliOut, i18n.Tf("bili.status.origin", orUnknown(st.Origin)))
	fmt.Fprintln(cliOut, i18n.Tf("bili.status.version", orUnknown(st.Version)))
	if st.Mode == compressModeAbsent && st.RuntimeHint != "" {
		fmt.Fprintln(cliOut, i18n.Tf("bili.status.hint", st.RuntimeHint))
	}
	return 0
}

func orUnknown(v string) string {
	if v == "" {
		return i18n.T("bili.status.unknown")
	}
	return v
}
