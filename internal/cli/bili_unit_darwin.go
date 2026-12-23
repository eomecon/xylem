// SPDX-License-Identifier: MIT
// AI-Generated: true

//go:build darwin

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/eomecon/xylem/internal/fsx"
	"github.com/eomecon/xylem/internal/i18n"
)

// The macOS deployment is one launchd agent, com.xylem.bili. It is named after
// this project so it can never collide with a billion-context agent the person
// running the shared daemon may have installed.

const biliLaunchdLabel = "com.xylem.bili"

// biliServiceUnitPath is ~/Library/LaunchAgents/com.xylem.bili.plist.
func biliServiceUnitPath() string {
	return filepath.Join(homeDir(), "Library", "LaunchAgents", biliLaunchdLabel+".plist")
}

// biliLaunchdLogPath is where launchd sends the proxy's stdout and stderr.
func biliLaunchdLogPath() string {
	return filepath.Join(homeDir(), "Library", "Logs", "xylem-bili.log")
}

// xmlEscape escapes the five characters that cannot appear raw in a plist
// string. Paths rarely need it, but a home directory may contain '&'.
func xmlEscape(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}

// renderBiliServiceUnit returns the plist body. RunAtLoad and KeepAlive make it
// behave like the systemd unit: start on login, restart on exit.
func renderBiliServiceUnit() (string, error) {
	exe, err := biliExecutable()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n")
	b.WriteString("<dict>\n")
	b.WriteString("  <key>Label</key>\n")
	b.WriteString("  <string>" + biliLaunchdLabel + "</string>\n")
	b.WriteString("  <key>ProgramArguments</key>\n")
	b.WriteString("  <array>\n")
	for _, arg := range []string{exe, "start", "-c", "xylem"} {
		b.WriteString("    <string>" + xmlEscape(arg) + "</string>\n")
	}
	b.WriteString("  </array>\n")
	b.WriteString("  <key>EnvironmentVariables</key>\n")
	b.WriteString("  <dict>\n")
	b.WriteString("    <key>HOME</key>\n")
	b.WriteString("    <string>" + xmlEscape(homeDir()) + "</string>\n")
	b.WriteString("    <key>PATH</key>\n")
	b.WriteString("    <string>" + xmlEscape(biliServicePathEnv()) + "</string>\n")
	b.WriteString("  </dict>\n")
	b.WriteString("  <key>RunAtLoad</key>\n")
	b.WriteString("  <true/>\n")
	b.WriteString("  <key>KeepAlive</key>\n")
	b.WriteString("  <true/>\n")
	b.WriteString("  <key>StandardOutPath</key>\n")
	b.WriteString("  <string>" + xmlEscape(biliLaunchdLogPath()) + "</string>\n")
	b.WriteString("  <key>StandardErrorPath</key>\n")
	b.WriteString("  <string>" + xmlEscape(biliLaunchdLogPath()) + "</string>\n")
	b.WriteString("</dict>\n")
	b.WriteString("</plist>\n")
	return b.String(), nil
}

// launchdDomain is gui/<uid>; bootstrapping into the GUI domain is what makes
// the agent start at login.
func launchdDomain() string { return "gui/" + fmt.Sprint(os.Getuid()) }

// installBiliService writes the plist and bootstraps it. Dry-run prints the
// file, its content and the two launchctl lines without creating anything.
func installBiliService(dryRun bool) error {
	unit, err := renderBiliServiceUnit()
	if err != nil {
		return err
	}
	path := biliServiceUnitPath()
	if dryRun {
		fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.unit_dryrun", path))
		fmt.Fprint(cliOut, unit)
		printCmd("launchctl", "bootout", launchdDomain(), path)
		printCmd("launchctl", "bootstrap", launchdDomain(), path)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(biliLaunchdLogPath()), 0o755); err != nil {
		return err
	}
	if err := fsx.WriteFileAtomic(path, []byte(unit), 0o644); err != nil {
		return err
	}
	fmt.Fprintln(cliOut, i18n.Tf("bili.deploy.unit_written", path))
	// bootout fails when the agent is not loaded yet; that is the normal
	// first-install path, so the error is deliberately ignored.
	_, _ = runCmdFn("launchctl", "bootout", launchdDomain(), path)
	if _, err := runCmdFn("launchctl", "bootstrap", launchdDomain(), path); err != nil {
		return fmt.Errorf(i18n.T("bili.deploy.launchctl_failed"), err)
	}
	return nil
}

// stopBiliService unloads the xylem-owned agent. purge additionally removes
// the plist and the dedicated config.
func stopBiliService(purge, dryRun bool) error {
	path := biliServiceUnitPath()
	if dryRun {
		fmt.Fprintln(cliOut, i18n.T("bili.stop.dryrun"))
		printCmd("launchctl", "bootout", launchdDomain(), path)
		if purge {
			printCmd("rm", "-f", path)
			printCmd("rm", "-f", BiliConfigPath())
		}
		return nil
	}
	// bootout fails when nothing is loaded; stopping an absent agent is not an
	// error for the caller.
	_, _ = runCmdFn("launchctl", "bootout", launchdDomain(), path)
	if purge {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.Remove(BiliConfigPath()); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
