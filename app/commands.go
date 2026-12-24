package main

import (
	"fmt"
	"os"
	"time"

	"github.com/eomecon/xylem/internal/cli"
	"github.com/eomecon/xylem/internal/core"
	"github.com/eomecon/xylem/internal/i18n"
	"github.com/eomecon/xylem/internal/modelspec"

	"github.com/spf13/cobra"
)

// newRootCmd assembles the xylem subcommand tree.
// One binary plays both roles: gateway and agent setup CLI:
//
//	xylem            print help
//	xylem serve      start the gateway in the foreground
//	xylem gateway    start the gateway in the background and return
//	xylem docker     start the gateway in Docker and return
//	xylem update     upgrade; optional gateway and version arguments
//	xylem tui        open the TUI (choose agent and model)
//	xylem status     show gateway and agent status
//	xylem setup      write agent config non-interactively
//	xylem lang       view / set language
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:          "xylem",
		Short:        i18n.T("cmd.short"),
		Long:         i18n.T("cmd.long"),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
	root.PersistentPreRun = func(cmd *cobra.Command, args []string) {
		lang, _ := cmd.Flags().GetString("lang")
		cli.InitLanguage(lang)
		// Language may already be used for Short/Long before parsing; reset it to the final language here
		root.Short = i18n.T("cmd.short")
		root.Long = i18n.T("cmd.long")
		refreshCommands(root)
		// One line on stderr while files still sit in the pre-split directory.
		// `migrate-data` itself must not print it above its own table.
		if cmd.Name() != "migrate-data" {
			cli.WarnLegacyLayout()
		}
	}
	root.PersistentFlags().String("lang", "", i18n.T("cmd.flag_lang"))

	var serveAddr string
	serve := &cobra.Command{
		Use:          "serve",
		Short:        i18n.T("cmd.serve.short"),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return startLocal(serveAddr)
		},
	}
	serve.Flags().StringVar(&serveAddr, "addr", ":10178", i18n.T("cmd.serve.addr"))
	root.AddCommand(serve)

	var gatewayAddr string
	gateway := &cobra.Command{
		Use:          "gateway",
		Short:        i18n.T("cmd.gateway.short"),
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cli.StartBackgroundGateway(gatewayAddr)
		},
	}
	gateway.Flags().StringVar(&gatewayAddr, "addr", ":10178", i18n.T("cmd.serve.addr"))
	gateway.AddCommand(newGatewayStartCommand())
	gateway.AddCommand(newGatewayStopCommand())
	gateway.AddCommand(newGatewayReloadCommand())
	gateway.AddCommand(newGatewayRestartCommand())
	gateway.AddCommand(newDockerCommand())
	root.AddCommand(gateway)
	root.AddCommand(newDockerCommand())

	tuiCmd := &cobra.Command{
		Use:   "tui",
		Short: i18n.T("cmd.tui.short"),
		Long:  i18n.T("cmd.tui.long"),
		RunE: func(cmd *cobra.Command, args []string) error {
			gw, err := prepareTUIGateway(cmd)
			if err != nil {
				return err
			}
			return cli.RunTUI(gw)
		},
	}
	tuiCmd.Flags().String("gateway", cli.DefaultGatewayURL(), i18n.T("cmd.tui.flag_gateway"))
	root.AddCommand(tuiCmd)

	loginCmd := &cobra.Command{
		Use:                "login",
		Short:              "设备码登录网关，token 存入 ~/.xylem/tui/credentials.json",
		DisableFlagParsing: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if code := cli.RunLogin(args); code != 0 {
				os.Exit(code)
			}
			return nil
		},
	}
	root.AddCommand(loginCmd)

	// `agent` (singular) is the superagent itself: it holds a gateway token and
	// nothing else. `agents` (plural, above) manages third-party coding agents
	// and is a different thing.
	agentCmd := &cobra.Command{
		Use:   "agent",
		Short: i18n.T("cmd.agent.short"),
	}
	{
		var model string
		var force, noBrowser bool
		var timeout time.Duration
		agentInit := &cobra.Command{
			Use:   "init",
			Short: i18n.T("cmd.agent.init.short"),
			Long:  i18n.T("cmd.agent.init.long"),
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, args []string) error {
				gw, _ := cmd.Flags().GetString("gateway")
				if code := cli.RunAgentInit(cli.AgentInitOptions{
					Gateway:   gw,
					Model:     model,
					Force:     force,
					Timeout:   timeout,
					NoBrowser: noBrowser,
				}); code != 0 {
					os.Exit(code)
				}
				return nil
			},
		}
		agentInit.Flags().String("gateway", cli.DefaultGatewayURL(), i18n.T("agent.init.flag_gateway"))
		agentInit.Flags().StringVar(&model, "model", "", i18n.T("agent.init.flag_model"))
		agentInit.Flags().BoolVar(&force, "force", false, i18n.T("agent.init.flag_force"))
		agentInit.Flags().DurationVar(&timeout, "timeout", cli.DefaultAgentInitTimeout, i18n.T("agent.init.flag_timeout"))
		agentInit.Flags().BoolVar(&noBrowser, "no-browser", false, i18n.T("agent.init.flag_no_browser"))
		agentCmd.AddCommand(agentInit)
	}
	root.AddCommand(agentCmd)

	setup := &cobra.Command{
		Use:                "setup",
		Short:              i18n.T("cmd.setup.short"),
		DisableFlagParsing: true, // args are parsed centrally by cli.RunSetup
		RunE: func(cmd *cobra.Command, args []string) error {
			if code := cli.RunSetup(args); code != 0 {
				os.Exit(code)
			}
			return nil
		},
	}
	root.AddCommand(setup)

	root.AddCommand(&cobra.Command{
		Use:                "migrate-data",
		Short:              i18n.T("cmd.migrate.short"),
		DisableFlagParsing: true, // --apply is parsed by cli.RunMigrateData
		RunE: func(cmd *cobra.Command, args []string) error {
			if code := cli.RunMigrateData(args); code != 0 {
				os.Exit(code)
			}
			return nil
		},
	})

	root.AddCommand(&cobra.Command{
		Use:   "status",
		Short: i18n.T("cmd.status.short"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if code := cli.RunStatus(); code != 0 {
				os.Exit(code)
			}
			return nil
		},
	})

	// `bili` reports — and on request deploys — the billion-context proxy.
	// deploy reuses a running shared instance instead of writing anything, and
	// stop only ever targets the xylem-owned service. The flags live here so
	// the root's persistent --lang keeps working for every action.
	var biliDryRun, biliPurge, biliOwn bool
	var biliGateway string
	var biliWindow int
	biliCmd := &cobra.Command{
		Use:   "bili [status|deploy|stop]",
		Short: i18n.T("cmd.bili.short"),
		Long:  i18n.T("cmd.bili.long"),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts := cli.BiliOptions{DryRun: biliDryRun, Purge: biliPurge, Own: biliOwn, GatewayURL: biliGateway, Window: biliWindow}
			if code := cli.RunBili(args, opts); code != 0 {
				os.Exit(code)
			}
			return nil
		},
	}
	biliCmd.Flags().BoolVar(&biliDryRun, "dry-run", false, i18n.T("bili.deploy.flag_dry"))
	biliCmd.Flags().BoolVar(&biliPurge, "purge", false, i18n.T("bili.stop.flag_purge"))
	biliCmd.Flags().BoolVar(&biliOwn, "own", false, i18n.T("bili.deploy.flag_own"))
	biliCmd.Flags().StringVar(&biliGateway, "gateway", cli.DefaultGatewayURL(), i18n.T("bili.deploy.flag_gateway"))
	biliCmd.Flags().IntVar(&biliWindow, "window", 0, i18n.T("bili.deploy.flag_window"))
	root.AddCommand(biliCmd)

	{
		var installID string
		var dryRun bool
		agentsCmd := &cobra.Command{
			Use:     "agents",
			Aliases: []string{"list"},
			Short:   i18n.T("cmd.agents.short"),
			RunE: func(cmd *cobra.Command, args []string) error {
				if installID != "" {
					os.Exit(cli.RunAgentInstall(installID, dryRun))
				}
				if code := cli.RunAgents(); code != 0 {
					os.Exit(code)
				}
				return nil
			},
		}
		agentsCmd.Flags().StringVar(&installID, "install", "", "agent id to install or update")
		agentsCmd.Flags().BoolVar(&dryRun, "dry-run", false, "print the install command without running it")
		root.AddCommand(agentsCmd)

		var syncFrom string
		modelsCmd := &cobra.Command{
			Use:   "models [list|sync]",
			Short: i18n.T("cmd.models.short"),
			RunE: func(cmd *cobra.Command, args []string) error {
				if syncFrom != "" {
					args = append([]string{"sync", "--from", syncFrom}, args...)
				}
				os.Exit(cli.RunModels(args))
				return nil
			},
		}
		modelsCmd.Flags().StringVar(&syncFrom, "from", "", "URL or path to sync the model table from")
		root.AddCommand(modelsCmd)
	}

	root.AddCommand(&cobra.Command{
		Use:   "lang [zh|en]",
		Short: i18n.T("cmd.lang.short"),
		Long:  i18n.T("cmd.lang.use"),
		RunE: func(cmd *cobra.Command, args []string) error {
			if code := cli.RunLang(args); code != 0 {
				os.Exit(code)
			}
			return nil
		},
	})

	root.AddCommand(&cobra.Command{
		Use:                "version",
		Short:              i18n.T("cmd.version.short"),
		DisableFlagParsing: true, // --check / --no-check are parsed by RunVersion
		Run: func(cmd *cobra.Command, args []string) {
			cli.RunVersion(args)
		},
	})

	upgrade := func(cmd *cobra.Command, args []string) error {
		if code := cli.RunUpgrade(args); code != 0 {
			os.Exit(code)
		}
		return nil
	}
	upgradeArgs := func(cmd *cobra.Command, args []string) error {
		return cli.ParseUpgradeArgs(args)
	}
	root.AddCommand(&cobra.Command{
		Use:          "upgrade [gateway] [version]",
		Short:        i18n.T("cmd.upgrade.short"),
		Long:         i18n.T("cmd.update.long"),
		SilenceUsage: true,
		Args:         upgradeArgs,
		RunE:         upgrade,
	})
	root.AddCommand(&cobra.Command{
		Use:          "update [gateway] [version]",
		Short:        i18n.T("cmd.update.short"),
		Long:         i18n.T("cmd.update.long"),
		SilenceUsage: true,
		Args:         upgradeArgs,
		RunE:         upgrade,
	})

	return root
}

// startLocal is xylem serve. It stays in the foreground and writes no state.
func startLocal(addr string) error {
	if core.MigrateLegacyConfig() != "" {
		fmt.Println(i18n.Tf("log.migrated", core.DefaultRegistryPath()))
	}
	// The console adds models by name only, so the table has to exist
	// before the first POST; a failure is a warning, never a hard stop.
	if modelspec.NeedsSync() {
		if _, err := modelspec.EnsureLocal(); err != nil {
			fmt.Fprintln(os.Stderr, i18n.Tf("setup.table_warn", err))
		}
	}
	return serveApp(addr)
}

func newGatewayStartCommand() *cobra.Command {
	var addr string
	cmd := &cobra.Command{
		Use:          "start",
		Short:        i18n.T("cmd.gateway.start.short"),
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cli.StartBackgroundGateway(addr)
		},
	}
	cmd.Flags().StringVar(&addr, "addr", ":10178", i18n.T("cmd.serve.addr"))
	return cmd
}

func newGatewayStopCommand() *cobra.Command {
	return &cobra.Command{
		Use:          "stop",
		Short:        i18n.T("cmd.gateway.stop.short"),
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cli.StopRecordedGateway()
		},
	}
}

func newGatewayReloadCommand() *cobra.Command {
	return &cobra.Command{
		Use:          "reload",
		Short:        i18n.T("cmd.gateway.reload.short"),
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cli.ReloadRecordedGateway()
		},
	}
}

func newGatewayRestartCommand() *cobra.Command {
	var addr string
	cmd := &cobra.Command{
		Use:          "restart",
		Short:        i18n.T("cmd.gateway.restart.short"),
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !cmd.Flags().Changed("addr") {
				addr = ""
			}
			return cli.RestartRecordedGateway(addr)
		},
	}
	cmd.Flags().StringVar(&addr, "addr", "", i18n.T("cmd.serve.addr"))
	return cmd
}

func newDockerCommand() *cobra.Command {
	var opts cli.DockerOptions
	var dryRun bool
	cmd := &cobra.Command{
		Use:          "docker",
		Short:        i18n.T("cmd.docker.short"),
		SilenceUsage: true,
		Args:         cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			opts.DryRun = dryRun
			if code := cli.StartDocker(opts); code != 0 {
				os.Exit(code)
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&opts.Port, "port", cli.DefaultDockerPort(), i18n.T("cmd.docker.port"))
	cmd.Flags().StringVar(&opts.Image, "image", cli.DefaultDockerImage(), i18n.T("cmd.docker.image"))
	cmd.Flags().StringVar(&opts.DataDir, "data", "", i18n.T("cmd.docker.data"))
	cmd.Flags().StringVar(&opts.Name, "name", cli.DefaultContainerName, i18n.T("cmd.docker.name"))
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, i18n.T("cmd.docker.dry_run"))
	return cmd
}

func main() {
	// Args may include --lang; parse it early so help / error messages also use the selected language
	preparseLang(os.Args)
	if err := newRootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}

// preparseLang scans --lang before cobra parses, so Short/Long and flag help use the right language.
func preparseLang(argv []string) {
	for i := 0; i < len(argv); i++ {
		if argv[i] == "--lang" && i+1 < len(argv) {
			if cli.InitLanguage(argv[i+1]) != "" {
				return
			}
		}
		if len(argv[i]) > 7 && argv[i][:7] == "--lang=" {
			if cli.InitLanguage(argv[i][7:]) != "" {
				return
			}
		}
	}
}

// prepareTUIGateway resolves this invocation's gateway and prints it.
// An invalid --gateway returns before the TUI starts and does not write.
func prepareTUIGateway(cmd *cobra.Command) (string, error) {
	raw, err := cmd.Flags().GetString("gateway")
	if err != nil {
		return "", err
	}
	gw, err := cli.ResolveTUIGateway(raw, cmd.Flags().Changed("gateway"))
	if err != nil {
		return "", err
	}
	fmt.Fprintln(cmd.OutOrStdout(), i18n.Tf("tui.using_gateway", gw))
	return gw, nil
}

// refreshCommands refreshes subcommand descriptions for the current language.
func refreshCommands(root *cobra.Command) {
	keys := map[string]string{
		"serve":   "cmd.serve.short",
		"gateway": "cmd.gateway.short",
		"start":   "cmd.gateway.start.short",
		"stop":    "cmd.gateway.stop.short",
		"reload":  "cmd.gateway.reload.short",
		"restart": "cmd.gateway.restart.short",
		"docker":  "cmd.docker.short",
		"tui":     "cmd.tui.short",
		"setup":   "cmd.setup.short",
		"status":  "cmd.status.short",
		"bili":    "cmd.bili.short",
		"agents":  "cmd.agents.short",
		"agent":   "cmd.agent.short",
		"models":  "cmd.models.short",
		"lang":    "cmd.lang.short",
		"version": "cmd.version.short",
		"upgrade": "cmd.upgrade.short",
		"update":  "cmd.update.short",
	}
	longKeys := map[string]string{
		"upgrade": "cmd.update.long",
		"update":  "cmd.update.long",
		"tui":     "cmd.tui.long",
		"bili":    "cmd.bili.long",
	}
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		for _, child := range c.Commands() {
			if key, ok := keys[child.Name()]; ok {
				child.Short = i18n.T(key)
			}
			if key, ok := longKeys[child.Name()]; ok {
				child.Long = i18n.T(key)
			}
			switch child.Name() {
			case "serve", "gateway", "start", "restart":
				if flag := child.Flags().Lookup("addr"); flag != nil {
					flag.Usage = i18n.T("cmd.serve.addr")
				}
			case "tui":
				if flag := child.Flags().Lookup("gateway"); flag != nil {
					flag.Usage = i18n.T("cmd.tui.flag_gateway")
				}
			case "docker":
				usage := map[string]string{
					"port":    "cmd.docker.port",
					"image":   "cmd.docker.image",
					"data":    "cmd.docker.data",
					"name":    "cmd.docker.name",
					"dry-run": "cmd.docker.dry_run",
				}
				for name, key := range usage {
					if flag := child.Flags().Lookup(name); flag != nil {
						flag.Usage = i18n.T(key)
					}
				}
			}
			walk(child)
		}
	}
	walk(root)
	root.PersistentFlags().Lookup("lang").Usage = i18n.T("cmd.flag_lang")
}
