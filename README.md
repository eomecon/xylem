# Xylem

<p align="right">
  <a href="README.zh-CN.md">简体中文</a> | <strong>English</strong>
</p>

[![ci](https://github.com/eomecon/xylem/actions/workflows/ci.yml/badge.svg)](https://github.com/eomecon/xylem/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/eomecon/xylem)](https://github.com/eomecon/xylem/releases/latest)
[![go](https://img.shields.io/badge/go-1.27%2B-blue)](go.mod)
[![license](https://img.shields.io/github/license/eomecon/xylem)](LICENSE)

Your agents work. Getting them onto models is the last mile.

Run a few agents and you end up with a key in each, as many config formats as agents, and three protocols to juggle. Change vendors and you edit every one of them. Xylem covers that last mile:

- **Keys in one place**: vendor keys sit in the gateway's local config; each agent just points at localhost — rotate a key once and every agent picks it up
- **Switch vendors in one place**: clients only ever know `127.0.0.1:10178`, so changing vendors is a gateway-side edit, not a round of edits across agents
- **Config written once**: `xylem tui` takes the agent and the model, writes each one in its own format, and backs the file up as `*.bak-<timestamp>` first

## Features

- **Three protocol entrypoints**: OpenAI Chat Completions, Anthropic Messages, OpenAI Responses (used by Codex CLI)
- **Agent status and one-key install**: `xylem agents` compares local versions with upstream (npm registry / GitHub Releases) and flags missing or outdated installs; press Enter in the TUI to run the official installer, then continue setup
- **Three ways to address a model**: `auto` selection, a concrete model name, or `provider:model` to pin a vendor
- **Observable**: records whether each request arrived, which model it hit, which client sent it, and how long it took
- **Operable**: a web console for vendors, models and routing; both vendors and models can be disabled individually
- **Single binary**: `xylem` is both gateway and CLI; static assets are embedded, no runtime dependencies
- **Bilingual**: CLI, console and logs support Chinese / English, following the system locale by default

Listens on `:10178` by default, console at `http://127.0.0.1:10178/ui/`. Adding a model asks for the
model name only — window, output, image support and the display name are filled in from the model table
(quality/cost/latency routing weights sit under “Advanced”, and can be left alone).

## Quick start

**1. Install**

```bash
# macOS / Linux (script from the official site)
curl -fsSL https://eomecon.com/xylem/install.sh | sh

# Pick a download source: github (default), gitee, gitcode; auto-selected by region
curl -fsSL https://eomecon.com/xylem/install.sh | sh -s -- --repo gitee
```

```powershell
# Windows (PowerShell; unpacks with the tar.exe shipped since Windows 10 1803)
irm https://eomecon.com/xylem/install.ps1 | iex
```

Installs to `/usr/local/bin` (or `~/.local/bin` when not writable). Use `XYLEM_VERSION=vX.Y.Z` to pin a version and `XYLEM_INSTALL_DIR` to change the target.

**2. Prepare config and start**

```bash
mkdir -p ~/.xylem && cp config/example.json ~/.xylem/config.json
chmod 600 ~/.xylem/config.json        # fill in vendor base_url and key
xylem serve                           # or xylem serve --addr :8080
```

**3. Connect an agent**

```bash
xylem tui                              # interactive: pick agent → pick model → write config
xylem setup --agent codex --model auto # non-interactive (--dry-run to preview)
xylem status                           # gateway status / models / current agent config
```

Write targets: Claude Code → `~/.claude/settings.json`; Codex CLI → `~/.codex/config.toml`.
Both are backed up to `*.bak-<timestamp>` first. Building from source: [docs/dev/development.md](https://eomecon.com/en/docs/xylem/dev-development).

**(Optional) Docker one-command startup**

No clone required. This installs the CLI, builds a local image from the Linux release binary for this machine's architecture, and starts the gateway in the background (data in `~/.xylem`, port `10178`):

```bash
curl -fsSL https://eomecon.com/xylem/install.sh | sh -s -- docker
```

`gateway docker` does the same thing. To run the gateway as a local process instead of a container:

```bash
curl -fsSL https://eomecon.com/xylem/install.sh | sh -s -- gateway
```

Windows takes the same two words (`docker` also builds that local image from the Linux release; it does not clone the repo):

```powershell
& ([scriptblock]::Create((irm https://eomecon.com/xylem/install.ps1))) docker
```

`XYLEM_PORT` sets the host port (default 10178), `XYLEM_HOME` sets the data directory (default `~/.xylem`), and `XYLEM_IMAGE` sets the local image tag (default `xylem-gateway:stable`). If the port is already in use, the script names that port and exits without stopping existing containers.

If you already have the repository, `make deploy` deploys the production stack from `deploy/env/prod.env`
(data in `/data/xylem/prod`), and `make dev` runs a local binary on `:10179` with data in `/data/xylem/dev`.
Defaults live only in `deploy/env/*.env`.

## Documentation

Every page below ships in English and Chinese, with a language switch at the site.

| Document | Contents |
|---|---|
| [Architecture](https://eomecon.com/en/docs/xylem/design-architecture) | Data flow, layering, layout, generated files |
| [Protocols](https://eomecon.com/en/docs/xylem/design-protocols) | Three entrypoints, request translation, SSE, auth status |
| [Routing](https://eomecon.com/en/docs/xylem/design-routing) | Addressing modes, priority, fallback, disable switches |
| [Configuration](https://eomecon.com/en/docs/xylem/guide-configuration) | `~/.xylem/config.json` fields, permissions, migration |
| [CLI](https://eomecon.com/en/docs/xylem/guide-cli) | Subcommands, argument precedence, write locations |
| [Development](https://eomecon.com/en/docs/xylem/dev-development) | Toolchain, build, adding routes, code conventions |
| [Release](https://eomecon.com/en/docs/xylem/dev-release) | Versioning, tag flow, release notes |
| [Troubleshooting](https://eomecon.com/en/docs/xylem/guide-troubleshooting) | Common issues and known pitfalls |

Agents and the files `xylem tui` / `xylem setup` write (`claude`, `codex`, `opencode`, `omp`, `hermes`): see the [CLI guide](https://eomecon.com/en/docs/xylem/guide-cli).

## Security boundary

- Only the three inference entrypoints require auth (a device token via `xylem login`, or `Authorization: Bearer` / `X-Api-Key`); loopback and private networks are trusted by default
- `/api/*`, `/ui/`, `/v1/models`, `/install`, `/download/xylem` are currently unauthenticated — **do not expose the gateway to the public internet**
- Stats append to `~/.xylem/stats.jsonl`; counters survive a restart and the file is trimmed past 5000 lines

## Contributing

The repo ships agent conventions in [`AGENTS.md`](AGENTS.md) (imported by Claude Code via `CLAUDE.md`):
build commands, layering rules, verification checklist and known pitfalls. Implementation code is
standard Go; routes use the standard library `net/http` `ServeMux` and there is no code-generation
toolchain (`app/routes_gen.go` is produced by `go run ./tools/genroutes` from `routes/routes.json`).

## Release

Pushing a `v*` tag triggers Actions, cross-compiling darwin/linux/windows × amd64/arm64 into
`xylem_<os>_<arch>.tar.gz` plus `checksums.txt`. Full flow: [docs/release.md](https://eomecon.com/en/docs/xylem/dev-release);
changes: [CHANGELOG.md](docs/en/CHANGELOG.md).

## AI Assistance Notice

This project is developed with AI assistance (code, documentation, tests). Please verify and validate on your own when using it. AI-generated content may contain errors or be incomplete.

## License

[MIT](LICENSE)
