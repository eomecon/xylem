# CLI

## One command, the last mile covered

Every agent has its own config format: toml, json, yaml. Switch a model and you're reading several docs.

`xylem` turns that into one command. No arguments prints help; subcommands handle the gateway and agent setup:

```text
xylem serve [--addr :10178]              Start the gateway (default :10178)
xylem login [--gateway URL]              Device-code login: confirm in the browser, then the token goes to ~/.xylem/credentials.json
xylem agent init [--gateway URL] [--model M] [--force] [--timeout 5m] [--no-browser]
                                         superagent install: device-code login, then write ~/.xylem/agent.yaml (gateway address + token only)
xylem tui [--gateway URL]                Interactive: pick an agent → pick a model → preview and write (logs in automatically without a token)
xylem status                             Gateway status, available models, each agent's current config
xylem agents                             Supported agents and install detection results
xylem setup --agent claude,codex \
            --model auto|provider:model \
            [--gateway URL] [--token TOKEN] [--dry-run] [--yes]
xylem lang [zh|en]                       Show / set the UI language
xylem version [--check|--no-check]       Print the version; in a terminal a newer version offers "press Enter to update"
xylem upgrade                            Update to the latest version directly (no prompt)
```

## login

Device-code login (the shape of the OAuth device flow): the client asks for a device code, the browser opens a
confirmation page where you click "Allow", and the gateway issues one token per device, stored in
`~/.xylem/credentials.json` (mode 600).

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
`~/.xylem/agent.yaml` (mode 0600).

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
| `--gateway` | Gateway address, `http://127.0.0.1:10178` by default |

Connects to the local gateway by default. If it is not running (the connection fails), the TUI shows an input box
for a remote address, e.g. `http://192.168.1.10:10178`. You can also run
`xylem tui --gateway http://host:10178` directly.

## setup

| Flag | Description |
|---|---|
| `--agent` | `claude`, `codex`, `opencode`, `omp`; comma-separated to handle several at once |
| `--model` | `auto`, a model name, or `provider:model` |
| `--gateway` | Gateway address, `http://127.0.0.1:10178` by default |
| `--token` | Device token; defaults to `XYLEM_TOKEN` / `XYLEM_API_KEY` / `~/.xylem/credentials.json`, and falls back to device login when none is found |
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
xylem models sync               # pull from models.dev → ~/.xylem/models.json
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
xylem version --check      # force the check in a non-interactive environment (report only, no update)
xylem version --no-check   # skip the check
xylem upgrade              # update directly, suitable for scripts
```

- Only prompts when both stdin and stdout are terminals; pipes and CI never trigger an update
- How it updates: download the platform's `xylem_<os>_<arch>.tar.gz`, unpack it over the current executable, and keep the old one as `xylem.bak-<timestamp>`
- `XYLEM_NO_UPDATE_CHECK=1` turns the check off entirely

## Language

```bash
xylem lang          # show the current language and where it comes from
xylem lang en       # writes to ~/.xylem/config.json
xylem --lang en status   # applies to this command only
```

Priority: `--lang` > `XYLEM_LANG` > `config.language` > system locale.

## Flag precedence

Gateway address: `--gateway` > `XYLEM_GATEWAY_URL` > `http://127.0.0.1:10178`

Device token: `--token` > `XYLEM_TOKEN` > `XYLEM_API_KEY` > `~/.xylem/credentials.json`

Reaching the gateway from the local machine (`127.0.0.1`) needs no token;
`XYLEM_AUTH_REQUIRE_LOCAL=1` can enforce validation there too.
