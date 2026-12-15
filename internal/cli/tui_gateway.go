// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/eomecon/xylem/internal/core"
	"github.com/eomecon/xylem/internal/fsx"
	"github.com/eomecon/xylem/internal/i18n"
)

// tuiGatewayFile is the remembered address for `xylem tui` only.
// It stays out of config.json and credentials.json.
const tuiGatewayFile = "tui-gateway"

// TUIGatewayPath is <config dir>/tui-gateway.
// The directory is XYLEM_CONFIG_DIR, then XYLEM_HOME, then ~/.xylem.
func TUIGatewayPath() string {
	return filepath.Join(core.ConfigDir(), tuiGatewayFile)
}

// ResolveTUIGateway chooses the address for this `xylem tui` run.
//
// changed reports pflag Changed("gateway"): the flag default is not a choice
// the user made. A changed flag is checked, stored, and used. Otherwise a
// stored address wins over XYLEM_GATEWAY_URL. The env value and the built-in
// loopback default are never written.
func ResolveTUIGateway(explicit string, changed bool) (string, error) {
	if changed {
		url, err := acceptGatewayURL(explicit)
		if err != nil {
			return "", err
		}
		if err := saveTUIGateway(url); err != nil {
			return "", err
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
	b, err := os.ReadFile(TUIGatewayPath())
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
