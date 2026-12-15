# CLI

## One command, the last mile covered

Every agent has its own config format: toml, json, yaml. Switch a model and you're reading several docs.

`xylem` turns that into one command. No arguments prints help; subcommands handle the gateway and agent setup:

```text
xylem serve [--addr :10178]              Run the gateway in the foreground and write no state (development, default :10178)
xylem gateway [--addr :10178]            Start the same gateway in the background; print the address, pid and log path, then return (dev machines only)
xylem docker [--port 10178]              Start the gateway with a local image via docker run -d (dev machines only; xylem gateway docker is the same)
xylem login [--gateway URL]              Device-code login: confirm in the browser, then the token goes to ~/.xylem/tui/credentials.json
xylem agent init [--gateway URL] [--model M] [--force] [--timeout 5m] [--no-browser]
                                         superagent install: device-code login, then write ~/.xylem/tui/agent.yaml (gateway address + token only)
xylem migrate-data [--apply]             sort files from the old ~/.xylem into the client and server roots (dry run by default)
xylem tui [--gateway URL]                Interactive: pick an agent → pick a model → preview and write (logs in automatically without a token; --gateway is remembered, and the address box accepts paste)
xylem status                             Gateway status, available models, each agent's current config
xylem agents                             Supported agents and install detection results
xylem setup --agent claude,codex \
            --model auto|provider:model \
            [--gateway URL] [--token TOKEN] [--dry-run] [--yes]
xylem lang [zh|en]                       Show / set the UI language
xylem version [--check|--no-check]       Print the version; --check only checks, with no upgrade and no restart
xylem update [gateway] [2.10.2|v2.10.2]  Upgrade the binary. gateway and the version may be given in either order
xylem upgrade [gateway] [2.10.2|v2.10.2] Same as update
```

## Starting the gateway

`xylem serve` stays in the foreground and writes no state. Use it for development; the terminal stays occupied.

`xylem gateway` starts the same gateway in the background. The parent prints the listen address, the pid and the log path, then exits. The pid in the state file is the process that is listening. Output is appended to `gateway.log` in the client directory. That directory is `XYLEM_CLIENT_DIR`, then `XYLEM_CONFIG_DIR`, then `~/.xylem/tui`.

When the port is already in use, the command names that port and exits. Processes and containers that are already there stay as they are.

`xylem docker` and `xylem gateway docker` run `docker run -d` with a local image, and the command returns. When the port is taken or the container name already exists, the command exits. Existing containers stay as they are.

These two subcommands are **for dev machines only**: they start a local gateway with the host uid and `XYLEM_HOME` / `XYLEM_PORT`, do not read `deploy/env/*.env`, and do not run the owner / port-ownership / version checks a real deployment needs.
Production always uses `make deploy` (manifest, three rules, rollback on failure); see [`docs/en/dev/deploy.md`](../dev/deploy.md).

On Windows the gateway still starts in the background. `xylem update` cannot read a process command line there, so it does not stop a process by pid. It upgrades the binary and says to restart the gateway manually.

## login

Device-code login (the shape of the OAuth device flow): the client asks for a device code, the browser opens a
confirmation page where you click "Allow", and the gateway issues one token per device, stored in
`~/.xylem/tui/credentials.json` (mode 600).

```bash
xylem login                       # defaults to http://127.0.0.1:10178, opens the browser
xylem login --gateway http://192.168.1.10:10178
```

The terminal prints the confirmation address and the device code; on an unattended machine with no browser, open
the printed URL yourself. The token is valid for 90 days and survives gateway restarts (it is stored in
`auth_tokens.json` in the config directory, mode 0600); the console can revoke it.

**Nobody types a key by hand**: local processes (127.0.0.1) are trusted directly; for remote or container setups
run `xylem login` once, and every later command carries the token.

## agent init

The install command for superagent (`xylem agent`, singular; the plural `xylem agents` manages detection and
installation of third-party coding agents — the two are not the same thing).

```bash
xylem agent init                                  # defaults to http://127.0.0.1:10178
xylem agent init --gateway http://192.168.1.10:10178 --model xylem-auto-1.1
```

Flow: request a device code → print the verification URL and user code → poll for the token → write
`~/.xylem/tui/agent.yaml` (mode 0600).

| Flag | Description |
|---|---|
| `--gateway` | Gateway address, `http://127.0.0.1:10178` by default |
| `--model` | Default model; empty hands model selection to the gateway |
| `--force` | Overwrite an existing `agent.yaml` (refused by default, and refused before a device code is requested) |
| `--timeout` | Longest wait for authorisation, `5m` by default and never beyond the device code's 10-minute lifetime |
| `--no-browser` | Do not open a browser automatically |

The file it writes has four fields only:

```yaml
gateway: http://127.0.0.1:10178
token: <device token issued by the gateway>
model: xylem-auto-1.1
created_at: 2026-12-10T00:10:30Z
```

**Hard rule**: if `agent.yaml` contains a provider-secret field (`api_key`, `secret`, or a value with the `sk-`
prefix, nested and inside lists too), loading fails and exits — an agent holds a gateway token, never a provider key.

## tui

| Flag | Description |
|---|---|
| `--gateway` | Gateway address. Specifying it once remembers it, so the next run can omit it; specifying it again changes it. The address box accepts paste |

`xylem tui` stores the remembered address in `tui-gateway` inside the client directory (mode 0600). The directory is `XYLEM_CLIENT_DIR`, then `XYLEM_CONFIG_DIR`, then `~/.xylem/tui`. That file is separate from `config.json` and `credentials.json`. When the client directory cannot be written (owned by another user, a read-only mount, a container) the run prints one warning, the address is not remembered, and the TUI still opens — the same for `--gateway` and for an address typed into the address box.

When `--gateway` was never given and nothing is remembered, the address is `XYLEM_GATEWAY_URL`, otherwise `http://127.0.0.1:10178`. Those defaults are not written to `tui-gateway`. The environment variable does not replace an address already remembered. `http://host:10178` and `host:10178` are stored as the same address. An empty address, or one that is not http/https after normalization, is not written and the TUI does not open.

Startup prints one line with the address in use. If the connection fails, the address box accepts typing and paste. Newlines in a paste are removed and do not connect by themselves; press Enter. Enter on an empty field still uses the default address and does not store it. The record changes only when a new valid address is confirmed. A failed connection does not erase the last valid address already remembered. For example, `http://192.168.1.10:10178`, or `xylem tui --gateway http://host:10178`.

## setup

| Flag | Description |
|---|---|
| `--agent` | `claude`, `codex`, `opencode`, `omp`; comma-separated to handle several at once |
| `--model` | `auto`, a model name, or `provider:model` |
| `--gateway` | Gateway address, `http://127.0.0.1:10178` by default |
| `--token` | Device token; defaults to `XYLEM_TOKEN` / `XYLEM_API_KEY` / `~/.xylem/tui/credentials.json`, and falls back to device login when none is found |
| `--dry-run` | Print only what would be written |
| `--yes` | Do not ask for confirmation |

Where it writes:

| Agent | File | Contents |
|---|---|---|
| Claude Code | `~/.claude/settings.json` | `ANTHROPIC_BASE_URL`, `ANTHROPIC_MODEL`, `CLAUDE_CODE_MAX_CONTEXT_TOKENS` |
| Codex CLI | `~/.codex/config.toml` | `model_provider`, `model`, `[model_providers.xylem]` |
| OpenCode | `~/.config/opencode/opencode.json(c)` | `model = xylem/<model>`, `providers.xylem` (package / baseURL / models) |
| omp | `~/.omp/agent/models.yml` + `config.yml` | `providers.xylem` (api / baseUrl / models), `modelRoles.default = xylem/<model>` |
| Hermes Agent | `~/.hermes/config.yaml` + `.env` | `providers.xylem` (api / key_env / `extra_headers.User-Agent: hermes-agent`), `model.provider=xylem`, `base_url`, `default` (the key goes in `.env`) |

Both back up the existing file as `*.bak-<timestamp>` before writing. After writing the Codex config, if the
app-server started before that modification time, it gets a SIGTERM so it restarts (otherwise the TUI reads a stale
provider list).

## models

Windows, output limits and image support are not maintained here but synced from
[models.dev](https://models.dev/api.json): upstreams list the same model's limits per provider and per reseller, and
sync takes one authoritative value per model — the provider's own entry when there is one, otherwise the value the
majority of resellers agree on (a single outlier does not skew it). The table is no longer stored in the repository:

```bash
xylem models                    # list the local table (fetched once when it is empty)
xylem models sync               # pull from models.dev → ~/.xylem/tui/models.json
xylem models sync --from URL    # use another source (self-hosted distribution / pinned snapshot)
```

- A new model is an upstream data change: one `xylem models sync` is enough, no code change or rebuild
- Lookup order: exact name first; a name with a provider prefix (`coding-zhipu/glm-5.3`) matches on its last segment, so however the gateway labels it, it hits
- Only family names across many models are kept (provider prefixes and tails such as `:free`/`@eu` are stripped); aliases unique to one reseller are not collected, so the table does not fill up with noise
- When the upstream supplies a `name` it goes into `display`: `setup` / an empty gateway catalog fills it into the config, so no hand-written human-readable name is needed
- When `setup` takes a window value: the gateway catalog wins over the local table; the local table only fills in models it does not know
- Offline with no sync yet: no window parameter is written (no guessing); `xylem models sync` fills it in once online
- `--model auto` never writes a window (Claude Code has `CLAUDE_CODE_MAX_CONTEXT_TOKENS` removed, omp gets no `contextWindow`); the gateway decides per request, so switching to another model later does not drag a stale window along

## Agent install and update

`xylem agents` compares the local version with the latest upstream at the same time (Claude Code / Codex against
the npm registry, OpenCode / omp against GitHub Releases):

```text
claude   Claude Code  ✓ 2.1.337
opencode OpenCode     ↑ update available → 2.4.5
```

- `Enter` on an agent in the TUI list: when it is not installed or can be updated, the install script runs first, then the list comes back and you continue to model selection
- Unattended install: `xylem agents --install opencode`; add `--dry-run` to print the command that would run

| Agent | Linux / macOS / WSL | Windows |
|---|---|---|
| Claude Code | `curl -fsSL https://claude.ai/install.sh \| bash` | `irm https://claude.ai/install.ps1 \| iex` |
| Codex CLI | `curl -fsSL https://chatgpt.com/codex/install.sh \| sh` | `powershell -ExecutionPolicy ByPass -c "irm https://chatgpt.com/codex/install.ps1 \| iex"` |
| OpenCode | `curl -fsSL https://opencode.ai/v2/install \| bash` | Desktop app: `https://opencode.ai/docs/#desktop` |
| omp | `curl -fsSL https://omp.sh/install \| sh` | `irm https://omp.sh/install.ps1 \| iex` |
| Hermes Agent | `curl -fsSL https://hermes-agent.nousresearch.com/install.sh \| bash` | `iex (irm https://hermes-agent.nousresearch.com/install.ps1)` |

## Update

```bash
xylem version              # in a terminal a new version waits for Enter; any other input skips
xylem version --check      # check only: no upgrade and no restart
xylem version --no-check   # skip the check
xylem update               # replace the binary only when a newer release exists, then restart a recorded gateway that is still running. Already current: stop, no restart
xylem upgrade              # same as update
xylem update gateway       # bring the binary to latest (no download when already current), then restart the recorded gateway if it is still running
xylem update 2.10.2        # only a three-part version. Download when newer. Refuse when older: no download, no restart
xylem update v2.10.2       # same as 2.10.2
xylem update gateway v2.10.2   # gateway and the version may be swapped. When the target is already current, skip the download and still restart
```

- Only prompts when both stdin and stdout are terminals; pipes and CI never trigger an update
- How it updates: download the platform's `xylem_<os>_<arch>.tar.gz`, unpack it over the current executable, and keep the old one as `xylem.bak-<timestamp>`
- `xylem update` and `xylem upgrade` do the same thing. With no arguments, the binary is replaced only when a newer release exists, and a gateway is restarted only after that replacement. The state file in the config directory has to match a gateway that is still running: a local process, including one `xylem gateway` started in the background, is replaced with a new background process, and the state file's pid is the new listener; a container is recreated from a rebuilt local image, and only when it carries the label `xylem.gateway=1`. The mount, port, and user stay the same
- `xylem update gateway` brings the binary up to the latest release first. When it is already current, nothing is downloaded, and the still-running gateway recorded in the state file is restarted so it uses the current binary. A local gateway uses the background start. A container gateway rebuilds the local image and replaces only the container labeled `xylem.gateway=1`
- A version has to look like `2.10.2` or `v2.10.2`, and it may come before or after `gateway`. It is downloaded only when it is newer than this binary. An older version is refused: nothing is downloaded and nothing is restarted. When `gateway` is set and the target is already this version, nothing is downloaded and the recorded gateway is still restarted if it is running
- No state, a state that does not match, or a gateway that is not running: only the binary is handled, the gateway is left alone, and the command says to restart it manually. A gateway that was not running is not started, and other containers are not stopped or deleted
- These names are refused: `xylem-gateway-gateway-1`, `xylem-kq-db`
- On Windows the command line cannot be read, so a pid cannot be confirmed as this gateway and is not stopped. A local gateway is left for a manual restart after the binary is upgraded. Background start itself still runs on Windows
- `xylem version --check` does not upgrade and does not restart
- An unknown argument fails immediately
- `XYLEM_NO_UPDATE_CHECK=1` turns the `xylem version` check off entirely
- The install scripts (`scripts/install.sh`, `scripts/install.ps1`) take a positional word `update`, combined with a version or `gateway`, for example `update`, `update v2.10.2`, `update gateway`. With none of `gateway`, `docker`, or `update`, the script still only installs the CLI. `update` installs that CLI version and then runs `xylem update gateway`, passing the version when one was given. The script does not stop containers. `update` cannot be combined with `docker`. `XYLEM_INSTALL_DRY_RUN=1` still exits before any download or docker, and prints the mode

## Data directories and migrate-data

The CLI writes two kinds of files, split by who owns them; neither root reads the other's files:

| Root | Location | Files |
|---|---|---|
| client | `~/.xylem/tui` (`XYLEM_CLIENT_DIR`; the pre-split `XYLEM_CONFIG_DIR` still applies here) | `credentials.json`, `tui-gateway`, `agent.yaml`, `models.json` |
| server | `XYLEM_HOME` from the deployment manifest (`XYLEM_SERVER_DIR` overrides) | `config.json`, `stats.jsonl`, `cooldown.json`, `auth_tokens.json` |

- An unwritable client directory does not affect the server; with an unwritable server directory, read-only commands still work.
- The old layout (everything in the `~/.xylem` root) is still readable: when the new location is missing, reads fall back there (read-only); writes always go to the new location. Startup prints a hint to run `xylem migrate-data`.

```bash
xylem migrate-data            # dry run: print source → target → action, touches nothing
xylem migrate-data --apply    # move for real; never overwrites, lists trajectory.jsonl / config.json.bak-*
```

The command is idempotent. Cutover order (migrate, then deploy) is in [`docs/en/dev/deploy.md`](../dev/deploy.md).

## Language

```bash
xylem lang          # show the current language and where it comes from
xylem lang en       # writes config.json in the server data directory (XYLEM_HOME from the manifest)
xylem --lang en status   # applies to this command only
```

Priority: `--lang` > `XYLEM_LANG` > `config.language` > system locale.

## Flag precedence

Gateway address: `--gateway` > `XYLEM_GATEWAY_URL` > `http://127.0.0.1:10178`

`xylem tui` is the exception: `--gateway` > the remembered address (`tui-gateway` in the client directory) > `XYLEM_GATEWAY_URL` > `http://127.0.0.1:10178`. Specifying it once remembers it, the next run can omit it, and specifying it again changes it. The environment variable does not replace a remembered address. The address box accepts paste.

Device token: `--token` > `XYLEM_TOKEN` > `XYLEM_API_KEY` > `~/.xylem/tui/credentials.json`

Reaching the gateway from the local machine (`127.0.0.1`) needs no token;
`XYLEM_AUTH_REQUIRE_LOCAL=1` can enforce validation there too.