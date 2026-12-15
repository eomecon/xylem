// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"unicode"

	"github.com/eomecon/xylem/internal/core"
	"github.com/eomecon/xylem/internal/fsx"
	"github.com/eomecon/xylem/internal/i18n"
)

// tuiGatewayFile is the remembered address for `xylem tui` only.
// It stays out of config.json and credentials.json.
const tuiGatewayFile = "tui-gateway"

// tuiWarnOut carries non-fatal warnings; tests swap it for a buffer.
var tuiWarnOut io.Writer = os.Stderr

// tuiWarnf prints one warning line without failing the command.
func tuiWarnf(format string, args ...any) {
	fmt.Fprintf(tuiWarnOut, format+"\n", args...)
}

// TUIGatewayPath is <client dir>/tui-gateway.
func TUIGatewayPath() string {
	return core.ClientPath(tuiGatewayFile)
}

// ResolveTUIGateway chooses the address for this `xylem tui` run.
//
// changed reports pflag Changed("gateway"): the flag default is not a choice
// the user made. A changed flag is checked, stored, and used. Otherwise a
// stored address wins over XYLEM_GATEWAY_URL. The env value and the built-in
// loopback default are never written.
//
// Storing is a convenience, not a requirement: when the client directory is
// not writable (another user owns it, a read-only mount, a container) the
// address is still returned for this run with one warning, so the TUI opens.
// Only an invalid address is an error.
func ResolveTUIGateway(explicit string, changed bool) (string, error) {
	if changed {
		url, err := acceptGatewayURL(explicit)
		if err != nil {
			return "", err
		}
		if err := saveTUIGateway(url); err != nil {
			tuiWarnf(i18n.Tf("tui.gateway_not_saved", url, err))
		}
		return url, nil
	}
	if url, ok := loadTUIGateway(); ok {
		return url, nil
	}
	return DefaultGatewayURL(), nil
}

// acceptGatewayURL normalizes raw and accepts only http or https with a host.
// Empty input is rejected here; callers that want the default handle that first.
func acceptGatewayURL(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New(i18n.Tf("tui.gateway_invalid", strings.TrimSpace(raw)))
	}
	norm := NormalizeGatewayURL(raw)
	u, err := url.Parse(norm)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New(i18n.Tf("tui.gateway_invalid", norm))
	}
	return norm, nil
}

func saveTUIGateway(url string) error {
	if err := fsx.WriteFileAtomic(TUIGatewayPath(), []byte(url+"\n"), 0o600); err != nil {
		return err
	}
	return os.Chmod(TUIGatewayPath(), 0o600)
}

func loadTUIGateway() (string, bool) {
	b, _, err := core.ReadClientFile(tuiGatewayFile)
	if err != nil {
		return "", false
	}
	url, err := acceptGatewayURL(strings.TrimSpace(string(b)))
	if err != nil {
		return "", false
	}
	return url, true
}

// sanitizeGatewayPaste keeps pasted text in the address field.
// Newlines and other control characters are dropped so a paste cannot submit.
func sanitizeGatewayPaste(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
