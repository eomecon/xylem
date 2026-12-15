// SPDX-License-Identifier: MIT
// AI-Generated: true

package core

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// Migration from the pre-split layout: everything used to sit in one directory
// (~/.xylem). `xylem migrate-data` sorts those files into the client root and
// the server root, refuses to overwrite, and only lists what it cannot classify
// (trajectory.jsonl, config.json.bak-*, anything else) so a human decides.

// ErrServerIsLegacy means the server root still resolves to the old shared
// directory, so there is nowhere to migrate server state to. The fix is to run
// with the deployment manifest (XYLEM_HOME set) or set XYLEM_SERVER_DIR.
var ErrServerIsLegacy = errors.New("server root is the legacy root")

// ErrNoLegacyLayout means the old directory does not exist.
var ErrNoLegacyLayout = errors.New("no legacy layout")

// MigrateAction says what the plan does with one file.
type MigrateAction int

const (
	// MigrateMove moves the file when the old location has it and the new one does not.
	MigrateMove MigrateAction = iota
	// MigrateConflict leaves the file where it is because the target already exists.
	MigrateConflict
	// MigrateInPlace means source and target are the same path (nothing to do).
	MigrateInPlace
	// MigrateLeftover is a file the split does not own; it is listed, never moved.
	MigrateLeftover
)

// Key is the i18n suffix for the action.
func (a MigrateAction) Key() string {
	switch a {
	case MigrateMove:
		return "move"
	case MigrateConflict:
		return "exists"
	case MigrateInPlace:
		return "inplace"
	default:
		return "leave"
	}
}

// MigrateEntry is one row of the before/after table.
type MigrateEntry struct {
	Name   string
	Source string
	Target string
	Action MigrateAction
	Root   string // "client" or "server"; empty for leftovers
}

// MigratePlan is the whole migration decision, computed before touching disk.
type MigratePlan struct {
	Legacy  string
	Client  string
	Server  string
	Entries []MigrateEntry
}

// Counts returns how many entries fall into each action.
func (p MigratePlan) Counts() map[MigrateAction]int {
	out := map[MigrateAction]int{}
	for _, e := range p.Entries {
		out[e.Action]++
	}
	return out
}

// PlanMigration inspects the legacy root and the two new roots. It never
// writes; ApplyMigration does that after a human has seen the table.
func PlanMigration() (MigratePlan, error) {
	plan := MigratePlan{Legacy: LegacyRoot(), Client: ClientDir(), Server: ServerDir()}
	if plan.Server == plan.Legacy {
		return plan, ErrServerIsLegacy
	}
	if st, err := os.Stat(plan.Legacy); err != nil || !st.IsDir() {
		return plan, ErrNoLegacyLayout
	}

	seen := map[string]bool{}
	add := func(name, root, target string) {
		seen[name] = true
		src := filepath.Join(plan.Legacy, name)
		if !fileExists(src) {
			return
		}
		action := MigrateMove
		switch {
		case src == target:
			action = MigrateInPlace
		case fileExists(target):
			action = MigrateConflict
		}
		plan.Entries = append(plan.Entries, MigrateEntry{
			Name: name, Source: src, Target: target, Action: action, Root: root,
		})
	}
	for _, name := range ClientFileNames {
		add(name, "client", ClientPath(name))
	}
	for _, name := range ServerFileNames {
		add(name, "server", ServerPath(name))
	}

	entries, err := os.ReadDir(plan.Legacy)
	if err != nil {
		return plan, err
	}
	for _, e := range entries {
		name := e.Name()
		if seen[name] || e.IsDir() {
			continue
		}
		plan.Entries = append(plan.Entries, MigrateEntry{
			Name:   name,
			Source: filepath.Join(plan.Legacy, name),
			Action: MigrateLeftover,
		})
	}
	// Moves and conflicts first (by name), leftovers after.
	sort.SliceStable(plan.Entries, func(i, j int) bool {
		li := plan.Entries[i].Action == MigrateLeftover
		lj := plan.Entries[j].Action == MigrateLeftover
		if li != lj {
			return !li
		}
		return plan.Entries[i].Name < plan.Entries[j].Name
	})
	return plan, nil
}

// ApplyMigration performs the moves. It reports how many files it moved.
// Empty directories are not created until there is something to put in them,
// so a dry run leaves the filesystem untouched.
func ApplyMigration(plan MigratePlan) (int, error) {
	var toCreate []string
	for _, e := range plan.Entries {
		if e.Action == MigrateMove {
			toCreate = append(toCreate, filepath.Dir(e.Target))
		}
	}
	for _, dir := range toCreate {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return 0, err
		}
	}
	moved := 0
	for _, e := range plan.Entries {
		if e.Action != MigrateMove {
			continue
		}
		if err := moveFileExclusive(e.Source, e.Target); err != nil {
			return moved, err
		}
		moved++
	}
	return moved, nil
}

// moveFileExclusive copies src to dst and then removes src. The copy goes
// through a temporary file in the destination directory, so a crash cannot
// leave a half-written target where a valid file used to be (files can cross
// filesystems here: ~/.xylem and /data are usually different mounts).
func moveFileExclusive(src, dst string) error {
	if fileExists(dst) {
		return os.ErrExist
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".migrate-tmp"
	_ = os.Remove(tmp)
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Remove(src)
}

// HasLegacyLayout reports whether the old shared directory still holds files
// that belong to one of the new roots. When the server root *is* the legacy
// root (a checkout without a manifest) nothing is out of place, so the answer
// is false and no notice is printed.
func HasLegacyLayout() bool {
	if ServerDir() == LegacyRoot() {
		return false
	}
	return len(LegacyLayoutFiles()) > 0
}

// LegacyLayoutFiles lists the classified files still sitting in the old root.
func LegacyLayoutFiles() []string {
	root := LegacyRoot()
	var out []string
	for _, name := range append(append([]string{}, ClientFileNames...), ServerFileNames...) {
		if fileExists(filepath.Join(root, name)) {
			out = append(out, name)
		}
	}
	return out
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
