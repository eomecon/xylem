// SPDX-License-Identifier: MIT
// AI-Generated: true

package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDeviceTokenFileSurvivesRestartAndRevoke(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, deviceTokenFileName)

	a, _ := newTestAuth()
	if err := attachDeviceTokenFile(a, path); err != nil {
		t.Fatal(err)
	}
	code, userCode, _, _, err := a.StartDevice("laptop")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Approve(userCode); err != nil {
		t.Fatal(err)
	}
	raw, _, err := a.Poll(code)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("auth token file mode = %o, want 0600", st.Mode().Perm())
	}

	b, _ := newTestAuth()
	if err := attachDeviceTokenFile(b, path); err != nil {
		t.Fatal(err)
	}
	if !b.Validate(raw) {
		t.Fatal("token must validate after a reload from the file")
	}
	listed := b.List()
	if len(listed) != 1 || listed[0].Label != "laptop" {
		t.Fatalf("console list after reload = %+v", listed)
	}
	if !b.Revoke(listed[0].ID) {
		t.Fatal("revoke must find the loaded token")
	}

	c, _ := newTestAuth()
	if err := attachDeviceTokenFile(c, path); err != nil {
		t.Fatal(err)
	}
	if c.Validate(raw) {
		t.Fatal("revoked token must not come back after a reload")
	}
	if len(c.List()) != 0 {
		t.Fatalf("revoked token still listed: %+v", c.List())
	}
}

func TestDeviceTokenFileMissingIsEmpty(t *testing.T) {
	a, _ := newTestAuth()
	path := filepath.Join(t.TempDir(), deviceTokenFileName)
	if err := attachDeviceTokenFile(a, path); err != nil {
		t.Fatal(err)
	}
	if len(a.List()) != 0 {
		t.Fatalf("missing file must load as no tokens, got %+v", a.List())
	}
}
