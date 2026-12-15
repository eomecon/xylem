// SPDX-License-Identifier: MIT
// AI-Generated: true

package cli

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/eomecon/xylem/internal/core"
	"github.com/eomecon/xylem/internal/i18n"
)

// RunMigrateData implements `xylem migrate-data [--apply]`.
//
// The pre-split layout kept client files (credentials, agent.yaml, tui-gateway,
// models.json) and server files (config.json, stats.jsonl, cooldown.json,
// auth_tokens.json) in one directory. This command sorts them into the two
// roots, never overwrites, and only lists files it does not own. The default is
// a dry run: the table is printed and nothing is written.
func RunMigrateData(args []string) int {
	fs := flag.NewFlagSet("migrate-data", flag.ContinueOnError)
	fs.SetOutput(cliErr)
	apply := fs.Bool("apply", false, i18n.T("migrate.flag_apply"))
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(cliErr, i18n.T("migrate.usage"))
		return 2
	}

	plan, err := core.PlanMigration()
	switch {
	case errors.Is(err, core.ErrServerIsLegacy):
		fmt.Fprintln(cliErr, i18n.Tf("migrate.err_server_legacy", plan.Server))
		return 1
	case errors.Is(err, core.ErrNoLegacyLayout):
		fmt.Fprintln(cliErr, i18n.Tf("migrate.err_no_legacy", plan.Legacy))
		return 1
	case err != nil:
		fmt.Fprintln(cliErr, i18n.Tf("migrate.err", err))
		return 1
	}

	fmt.Fprintf(cliOut, i18n.T("migrate.roots"), plan.Legacy, plan.Client, plan.Server)
	fmt.Fprintln(cliOut)
	fmt.Fprintf(cliOut, i18n.T("migrate.table_header"),
		i18n.T("migrate.col_file"), i18n.T("migrate.col_target"), i18n.T("migrate.col_action"))
	for _, e := range plan.Entries {
		target := e.Target
		if e.Action == core.MigrateLeftover {
			target = i18n.T("migrate.no_target")
		}
		fmt.Fprintf(cliOut, "%-24s %-46s %s\n", e.Name, target, i18n.T("migrate.action."+e.Action.Key()))
	}
	counts := plan.Counts()

	if !*apply {
		fmt.Fprintln(cliOut)
		fmt.Fprintf(cliOut, i18n.T("migrate.dry_summary"),
			counts[core.MigrateMove], counts[core.MigrateConflict], counts[core.MigrateLeftover])
		fmt.Fprintln(cliOut)
		printMigrateHints(counts, plan.Client, plan.Server)
		return 0
	}

	moved, err := core.ApplyMigration(plan)
	if err != nil {
		fmt.Fprintln(cliErr, i18n.Tf("migrate.err", err))
		return 1
	}
	fmt.Fprintln(cliOut)
	fmt.Fprintf(cliOut, i18n.T("migrate.applied"), moved,
		counts[core.MigrateConflict], counts[core.MigrateLeftover])
	fmt.Fprintln(cliOut)
	printMigrateHints(counts, plan.Client, plan.Server)
	return 0
}

func printMigrateHints(counts map[core.MigrateAction]int, client, server string) {
	if counts[core.MigrateConflict] > 0 {
		fmt.Fprintf(cliOut, i18n.T("migrate.conflict_hint")+"\n", client, server)
	}
	if counts[core.MigrateLeftover] > 0 {
		fmt.Fprintln(cliOut, i18n.T("migrate.leftover_hint"))
	}
}

// WarnLegacyLayout prints one line on stderr when the old shared directory
// still holds files the split moved. It is skipped when the server root is the
// old directory (a checkout without a manifest has nothing out of place) and
// when XYLEM_NO_MIGRATE_NOTICE=1.
func WarnLegacyLayout() {
	if os.Getenv("XYLEM_NO_MIGRATE_NOTICE") == "1" {
		return
	}
	if !core.HasLegacyLayout() {
		return
	}
	fmt.Fprintln(os.Stderr, i18n.Tf("migrate.notice", core.LegacyRoot()))
}
