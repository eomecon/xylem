// SPDX-License-Identifier: MIT
// AI-Generated: true

package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/eomecon/xylem/internal/fsx"
)

// Device tokens live in the config directory so a restart keeps devices
// logged in without a database. Only the token hash is stored; the raw
// value is returned once, at issue time. The file mode is 0600.

const deviceTokenFileName = "auth_tokens.json"

// DeviceTokenPath is <config dir>/auth_tokens.json.
func DeviceTokenPath() string {
	return filepath.Join(ConfigDir(), deviceTokenFileName)
}

// deviceTokenRecord is the on-disk shape. AuthToken.Hash is json:"-" so the
// console never sees it; the file has to keep the hash or a restart cannot
// validate the token.
type deviceTokenRecord struct {
	ID        string    `json:"id"`
	Hash      string    `json:"hash"`
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"created_at"`
	LastUsed  time.Time `json:"last_used,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
}

type deviceTokenFile struct {
	Tokens []deviceTokenRecord `json:"tokens"`
}

// fileDeviceTokens serializes read-modify-write of the token file. Approve
// and Revoke can overlap, and a torn write would drop every logged-in device.
type fileDeviceTokens struct {
	mu   sync.Mutex
	path string
}

// AttachDeviceTokenFile loads tokens from DeviceTokenPath and keeps later
// issues and revocations in that file. A missing file is an empty set, not
// an error. A corrupt file is returned so the caller can warn and keep
// serving; it is not truncated.
func AttachDeviceTokenFile() error {
	return attachDeviceTokenFile(DefaultAuth(), DeviceTokenPath())
}

func attachDeviceTokenFile(a *AuthManager, path string) error {
	s := &fileDeviceTokens{path: path}
	return a.AttachPersistence(s.load, s.save, s.remove)
}

func (s *fileDeviceTokens) load() ([]AuthToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	recs, err := s.read()
	if err != nil {
		return nil, err
	}
	out := make([]AuthToken, 0, len(recs))
	for _, rec := range recs {
		if rec.Hash == "" || rec.ID == "" {
			continue
		}
		out = append(out, rec.toAuth())
	}
	return out, nil
}

func (s *fileDeviceTokens) save(tok AuthToken) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	recs, err := s.read()
	if err != nil {
		return err
	}
	next := recordFromAuth(tok)
	replaced := false
	for i, rec := range recs {
		if rec.ID == tok.ID {
			recs[i] = next
			replaced = true
			break
		}
	}
	if !replaced {
		recs = append(recs, next)
	}
	return s.write(recs)
}

func (s *fileDeviceTokens) remove(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	recs, err := s.read()
	if err != nil {
		return err
	}
	kept := make([]deviceTokenRecord, 0, len(recs))
	for _, rec := range recs {
		if rec.ID != id {
			kept = append(kept, rec)
		}
	}
	return s.write(kept)
}

func (s *fileDeviceTokens) read() ([]deviceTokenRecord, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	var f deviceTokenFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, err
	}
	return f.Tokens, nil
}

func (s *fileDeviceTokens) write(recs []deviceTokenRecord) error {
	if recs == nil {
		recs = []deviceTokenRecord{}
	}
	data, err := json.MarshalIndent(deviceTokenFile{Tokens: recs}, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return fsx.WriteFileAtomic(s.path, data, 0o600)
}

func (r deviceTokenRecord) toAuth() AuthToken {
	return AuthToken{
		ID:        r.ID,
		Hash:      r.Hash,
		Label:     r.Label,
		CreatedAt: r.CreatedAt,
		LastUsed:  r.LastUsed,
		ExpiresAt: r.ExpiresAt,
	}
}

func recordFromAuth(tok AuthToken) deviceTokenRecord {
	return deviceTokenRecord{
		ID:        tok.ID,
		Hash:      tok.Hash,
		Label:     tok.Label,
		CreatedAt: tok.CreatedAt,
		LastUsed:  tok.LastUsed,
		ExpiresAt: tok.ExpiresAt,
	}
}
