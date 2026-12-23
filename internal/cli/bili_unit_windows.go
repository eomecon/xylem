// SPDX-License-Identifier: MIT
// AI-Generated: true

//go:build windows

package cli

import (
	"errors"
	"fmt"

	"github.com/eomecon/xylem/internal/i18n"
)

// Windows has no user-level service manager this CLI can drive without
// elevation, so deploy only prints the commands a person would run. The status
// probe still works: an instance someone started by hand is reused normally.

// biliServiceUnitPath has no meaning on Windows; the task is registered by
// hand. The function still exists so the package has one shape on every OS.
func biliServiceUnitPath() string { return "" }

// renderBiliServiceUnit returns no unit: there is nothing to render.
func renderBiliServiceUnit() (string, error) {
	return "", errors.New(i18n.T("bili.deploy.windows_unsupported"))
}

// installBiliService prints the manual commands and reports that automatic
// deployment is unsupported. Machine-wide service registration needs
// administrator rights and would outlive the user's own install, so it is not
// attempted here.
func installBiliService(dryRun bool) error {
	fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.windows_manual", BiliConfigPath(), biliOwnPort))
	printCmd("bili", "start", "-c", "xylem")
	return errors.New(i18n.T("bili.deploy.windows_unsupported"))
}

// stopBiliService prints how to stop a hand-started instance; there is no
// service to unload.
func stopBiliService(purge, dryRun bool) error {
	fmt.Fprintln(cliOut, i18n.T("bili.stop.windows_manual"))
	return errors.New(i18n.T("bili.deploy.windows_unsupported"))
}
