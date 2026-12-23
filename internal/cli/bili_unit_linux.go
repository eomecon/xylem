// SPDX-License-Identifier: MIT
// AI-Generated: true

//go:build linux

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/eomecon/xylem/internal/fsx"
	"github.com/eomecon/xylem/internal/i18n"
)

// The Linux deployment is one systemd --user unit. It is named xylem-bili and
// nothing else: the shared billion-context.service on 8787 is a different unit
// owned by the person running it, and no command here may name it.

const biliSystemdUnitFile = "xylem-bili.service"

// biliServiceUnitPath is $XDG_CONFIG_HOME|~/.config/systemd/user/xylem-bili.service.
func biliServiceUnitPath() string {
	dir := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if dir == "" {
		dir = filepath.Join(homeDir(), ".config")
	}
	return filepath.Join(dir, "systemd", "user", biliSystemdUnitFile)
}

// renderBiliServiceUnit returns the unit body. ExecStart runs the same bili
// binary this process found, with `-c xylem` selecting the dedicated config;
// the PATH carries the node directory because the npm shim is a script with a
// node shebang.
func renderBiliServiceUnit() (string, error) {
	exe, err := biliExecutable()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("[Unit]\n")
	b.WriteString("Description=billion-context proxy for xylem (127.0.0.1:" + fmt.Sprint(biliOwnPort) + ")\n")
	b.WriteString("After=network-online.target\n")
	b.WriteString("Wants=network-online.target\n")
	b.WriteString("StartLimitIntervalSec=0\n\n")
	b.WriteString("[Service]\n")
	b.WriteString("Type=simple\n")
	b.WriteString("Environment=HOME=" + homeDir() + "\n")
	b.WriteString("Environment=PATH=" + biliServicePathEnv() + "\n")
	b.WriteString("ExecStart=" + exe + " start -c xylem\n")
	b.WriteString("Restart=always\n")
	b.WriteString("RestartSec=3\n")
	b.WriteString("StandardOutput=journal\n")
	b.WriteString("StandardError=journal\n\n")
	b.WriteString("[Install]\n")
	b.WriteString("WantedBy=default.target\n")
	return b.String(), nil
}

// installBiliService writes the unit and enables it. Dry-run prints the file,
// its content and the two systemctl lines without creating anything.
func installBiliService(dryRun bool) error {
	unit, err := renderBiliServiceUnit()
	if err != nil {
		return err
	}
	path := biliServiceUnitPath()
	if dryRun {
		fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.unit_dryrun", path))
		fmt.Fprint(cliOut, unit)
		printCmd("systemctl", "--user", "daemon-reload")
		printCmd("systemctl", "--user", "enable", "--now", biliServiceName)
		return nil
	}
	if err := fsx.WriteFileAtomic(path, []byte(unit), 0o644); err != nil {
		return err
	}
	fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.unit_written", path))
	if _, err := runCmdFn("systemctl", "--user", "daemon-reload"); err != nil {
		return fmt.Errorf(i18n.T("bili.deploy.systemctl_failed"), err)
	}
	if _, err := runCmdFn("systemctl", "--user", "enable", "--now", biliServiceName); err != nil {
		return fmt.Errorf(i18n.T("bili.deploy.systemctl_failed"), err)
	}
	return nil
}

// stopBiliService stops and disables the xylem-owned unit. purge additionally
// removes the unit file and the dedicated config, so a later deploy starts from
// a clean state.
func stopBiliService(purge, dryRun bool) error {
	cmds := [][]string{
		{"systemctl", "--user", "stop", biliServiceName},
		{"systemctl", "--user", "disable", biliServiceName},
	}
	if dryRun {
		fmt.Fprintln(cliOut, i18n.T("bili.stop.dryrun"))
		for _, c := range cmds {
			printCmd(c[0], c[1:]...)
		}
		if purge {
			printCmd("rm", "-f", biliServiceUnitPath())
			printCmd("systemctl", "--user", "daemon-reload")
			printCmd("rm", "-f", BiliConfigPath())
		}
		return nil
	}
	for _, c := range cmds {
		if _, err := runCmdFn(c[0], c[1:]...); err != nil {
			return fmt.Errorf(i18n.T("bili.stop.systemctl_failed"), err)
		}
	}
	if purge {
		if err := os.Remove(biliServiceUnitPath()); err != nil && !os.IsNotExist(err) {
			return err
		}
		if _, err := runCmdFn("systemctl", "--user", "daemon-reload"); err != nil {
			return fmt.Errorf(i18n.T("bili.stop.systemctl_failed"), err)
		}
		if err := os.Remove(BiliConfigPath()); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
