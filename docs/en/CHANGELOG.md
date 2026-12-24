# Changelog

<p align="right">
  <a href="../../CHANGELOG.md"><img alt="简体中文" src="https://img.shields.io/badge/%E7%AE%80%E4%BD%93%E4%B8%AD%E6%96%87-%E2%86%92-6e7781?style=flat-square"></a>
  <img alt="English" src="https://img.shields.io/badge/English-%E2%9C%93-2f81f7?style=flat-square">
</p>

All notable changes are documented here. Format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/).
Versions are three-part `MAJOR.MINOR.PATCH` since 2.6.0, following
[SemVer](https://semver.org/); a release is cut only for changes that deserve one (dependency
bumps, CI, docs and refactors wait for the next version). See `docs/dev/release.md`.

## [2.10.4] - 2026-12-24

### Added
- **The local gateway supports `start` / `stop` / `reload` / `restart`.** `xylem gateway` with no subcommand still starts in the background; `start` is the same. `stop` / `reload` / `restart` act only on the local process recorded in `gateway-run.json`, and a command-line mismatch sends no signal. `reload` sends `SIGHUP`; the gateway re-reads `config.json` and the model table and keeps the same process. A bad file leaves the previous in-memory catalog. `restart` stops and starts again, and fails when nothing is running. Foreground `xylem serve` reloads on `SIGHUP` as well. On Windows `reload` fails and points to `restart`. `xylem docker` and `make deploy` are unchanged.

### Fixed
- **Adding a model no longer wedges the console and APIs.** A request used to hold the registry read lock for the whole upstream call, including streams, and then take the same read lock again. `AddModel` then waited for the write lock, and once a writer was queued every later reader blocked, which deadlocked the process. Routing now snapshots under a short lock and talks to the upstream after releasing it, so an in-flight request no longer blocks a config write.

## [2.10.3] - 2026-12-23

### Added
- **`xylem bili status|deploy|stop`.** Probes, deploys, and stops the billion-context compression proxy (command `bili`). `status` is a read-only probe of `127.0.0.1:8787` (the shared instance) and `127.0.0.1:18790` (the xylem-owned one), reporting `reuse`/`own`/`absent` plus the version. `deploy` reuses a running shared instance and writes nothing; otherwise it registers `xylem-bili` on 18790 with its own config at `~/.config/billion-context/xylem.json` (`systemd --user` on Linux, launchd on macOS, manual commands only on Windows), and declares `providers["http://127.0.0.1:10178"].models["xylem-auto-1.1"].context` in the owned instance's config (the smallest known window, matching auto selection). `stop` only stops `xylem-bili` and never touches the shared instance on 8787. `deploy` and `stop` both accept `--dry-run` (print, do not execute); `deploy --own` forces the owned instance; `stop --purge` also removes the unit file and the owned config.
- **`xylem tui` gained a context-compression stage.** After the model is picked it shows whether bili is deployed (`reuse 8787` / `own 18790` / `not deployed`, with version and endpoint); when deployed, the write goes through the compression chain. When nothing is deployed and `node` + `bili` are on PATH, `d` runs `xylem bili deploy --own` and re-probes; otherwise it just hints and writes the direct gateway. A running owned instance also refreshes the window declaration, shown as `window: declared …` / `window: unchanged` / a one-line warning; a failure never blocks continuing.
- **`xylem setup --compress off|auto`.** Default `off`, identical to before; `auto` rewrites the agent base URL to the `/bili/` prefix when a deployed proxy is detected, and otherwise writes the direct gateway with a note.
- **`xylem bili deploy --window N`.** Declares that exact context window and skips the `/v1/models` probe and the local model table — the fallback for a routed model neither of them knows.
- **One deployment path: `make deploy`.** It reads `deploy/env/<env>.env`, builds, tags both `<version>` and `stable`, runs `compose up -d`, waits for `/health`, checks the three rules, then records the image in `<XYLEM_HOME>/.last-good`. Any failure rolls back to `.last-good` automatically and explains why. `FRESH=1` skips rollback for a first install and `SKIP_BUILD=1` is for troubleshooting; the path and checks stay the same. `make stable-docker` / `make dev-docker` remain as old names for the same path.
- **One manifest: `deploy/env/prod.env` and `deploy/env/dev.env`.** Each pins `HOST_UID`, `HOST_GID`, `XYLEM_PORT`, `XYLEM_HOME`, `XYLEM_IMAGE`, `COMPOSE_PROJECT_NAME` (prod 1001/1001/10178/`/data/xylem/prod`/`xylem-gateway:stable`/`xylem-gateway`, dev 1001/1001/10179/`/data/xylem/dev`/`xylem-gateway:dev`/`xylem-verify`). Both compose and the Makefile read them, and a missing value fails. New `make bootstrap-dirs` creates the directories once with the right owner.
- **Three startup rules.** The container entrypoint checks that the mounted data directory is owned by `HOST_UID` and that `xylem version` matches the version stamped at build time, printing both values and exiting on a mismatch. `make deploy` additionally checks that the port holder belongs to this environment's compose project, and that container version == version tag == `xylem.version` label while `xylem.git-sha` equals the HEAD it was built from.
- **Client and server state live in two data roots.** `ClientDir()` defaults to `~/.xylem/tui` (`XYLEM_CLIENT_DIR` overrides; the pre-split `XYLEM_CONFIG_DIR` only moves this root) and holds `credentials.json`, `tui-gateway`, `agent.yaml`, `models.json`. `ServerDir()` takes `XYLEM_HOME` from the deployment manifest (`XYLEM_SERVER_DIR` overrides) and holds `config.json`, `stats.jsonl`, `cooldown.json`, `auth_tokens.json`. An unwritable client directory does not affect the server; with an unwritable server directory, read-only commands still work.
- **`xylem migrate-data [--apply]`.** Dry run by default: it prints a source → target → action table and touches nothing. `--apply` moves. Existing targets are never overwritten, and files such as `trajectory.jsonl` or `config.json.bak-*` are only listed. Idempotent and safe to re-run.
- **The old layout is still readable.** When the new location is missing, reads fall back to the old `~/.xylem` root (read-only); writes always go to the new location. Startup prints one line to run `xylem migrate-data`.
- **The console judges the cache on recent requests and warns when it cannot stick.** Stats used to report only the cumulative `hit_rate`, diluted by traffic from before a fix. Every provider and model now also carries an in-memory rolling window — `recent_requests` / `recent_prompt_tokens` / `recent_cached_in` / `recent_cache_write` / `recent_hit_rate` — plus `header_rate`, the share of requests that arrived with a session header; the cumulative fields stay as they were. A verdict needs 20+ requests and 100k+ prompt tokens in the window and real cache counts: an OpenCode relay (provider name or base URL on `opencode.ai`) reports `warning: session_header` when the hit rate is under 90% and at least half the requests came without a session header; any other provider reports `warning: low_hit` below 60%. The console shows the warning, its text and each request's `session_header`, instead of leaving the operator to guess why the hit rate is 0.

### Changed
- **`setup --dry-run` preview redacts credential values** (security). The preview prints the whole target config, which may already contain a plaintext `ANTHROPIC_AUTH_TOKEN` / `api_key`. Values whose key looks like a credential (`*token`, `*_key`, `*secret`, `*password`, `authorization`, case-insensitive and ignoring `-`/`_`) are now replaced with `***`, and a closing line says how many were hidden. Values shorter than 6 characters (`key: "on"`) are left alone, and `Authorization: Bearer <token>` keeps the scheme while masking the token. **Preview only; the real write keeps the original values.**
- **Production data no longer lives in anyone's home directory.** prod uses `/data/xylem/prod`, dev uses `/data/xylem/dev`; `make dev` / `make tui` / `make status` / `make stable` follow, ports stay 10179 / 10178.
- **`xylem gateway` / `xylem docker` are documented as dev-machine only.** `--help`, `cmd.long` and `docs/guide/cli.md` say production deploys with `make deploy`; both commands still work with the host uid and `XYLEM_HOME`/`XYLEM_PORT`.
- **The image version is stamped correctly.** The Dockerfile `-ldflags` now targets `internal/version.Version` (it pointed at a symbol that does not exist), so `xylem version` in the container matches the tag.
- **Containers name both roots.** `XYLEM_HOME` (server root) and `XYLEM_CLIENT_DIR` are set in compose and by `xylem docker`, so the client root no longer falls inside the mount.
- **`make deploy` shows its own evidence.** It ends by printing the env file, image tag, git sha, data directory and owner; a deployment trusts the release image and the manifest only, never the compose file or code version lying in a working directory.
- **GitHub Releases is the only distribution channel.** Both install scripts drop the `--repo` argument and the whole region-based source selection (it asked `ipinfo.io` and sent `CN` to the Gitee mirror) and download from `https://github.com/eomecon/xylem/releases` only. `XYLEM_VERSION` (pin), `XYLEM_INSTALL_DIR` (target directory) and `XYLEM_BASE_URL` (override the download root for an offline/local source; needs a version) stay. The public entry point stays `https://eomecon.com/xylem/install.sh`.
- **`/api/providers/:name/test` can probe a specific model.** An optional `?model=` names any model configured on that provider (a disabled one included); without it the first enabled model is tested as before. A name that is not configured on the provider is a 400. The console's model picker and curl preview follow the selection.
- **`xylem hermes` writes `session_affinity_header = x-opencode-session`** on the xylem provider. Hermes then sends one stable `x-opencode-session` per conversation, which the gateway forwards untouched so OpenCode's prefix cache stays warm across turns; without it the gateway mints a fresh random value per request and the upstream treats every call as a new session. Restart hermes-gateway after applying it — the `xylem hermes` hint says so too.

### Removed
- **The Gitee / GitCode mirror machinery is gone.** `.github/workflows/mirror.yml`, `scripts/sync-code.sh`, `scripts/publish-readme.sh`, `scripts/sync-repo-secrets.sh` and `scripts/upload-release.sh` are deleted, along with `docs/readme/platforms/{gitee,gitcode}.json` and the two platform READMEs under `docs/readme/out/`. `readme.py` now has a single GitHub manifest and no cross-host mention lint. The `--repo github|gitee|gitcode` argument goes with it, so an old command line carrying `--repo` exits as an unknown option. The website copy of the scripts used to be pushed by `upload-release.sh`; the new `scripts/sync-install-to-website.sh` (`make sync-website`) does that now.
- **Bare `docker compose up` is retired.** Compose no longer carries guessable fallbacks such as `${HOST_UID:-1000}` or `${XYLEM_HOME:-${HOME}/.xylem}`; without an env file it fails outright. `.env.example` and `docker-compose.verify.yml` are deleted.
- **`chown … || true` is retired.** A wrong owner now stops the container instead of being "fixed up" and left running.
- **SurrealDB leftovers are gone.** The `XYLEM_SURREAL_*` documentation, the `xylem-gateway-surrealdb-1` protected container name, and `docs/design/superagent-kb.md` (a retired design that depended on SurrealDB) are deleted. The statistics projection was retired in 2.10.1; re-enabling it requires a separately run database and explicit configuration — there is no default endpoint.

### Fixed
- **`xylem bili status` can see the owned instance.** It used to report only the reuse-first verdict, so a running 18790 still read `mode: reuse`. Both ports are now probed and reported on separate `shared:` / `own:` lines (`absent` / `up <version>` each), followed by a `routing:` line saying which one is used; `mode:` / `origin:` / `version:` keep their old values. The `window:` line reports the owned config's declaration, and says it is missing when it is.
- **The owned instance no longer shares 8787's session store.** `xylem.json` now sets `sessions.dir = ~/.local/share/billion-context/sessions-xylem` (honouring `XDG_DATA_HOME`). Both instances used to share `~/.local/share/billion-context/sessions/index.db`; bili itself warns about two processes walking the same session alarms, and its log showed `live foreign writer pid …`. An existing owned config gains the key on the next `deploy` with every other key left alone; the 8787 config and service are never touched.
- **The window declaration is no longer skipped silently, and matches `xylem models`' `auto` row.** In a real deploy every `/v1/models` entry came back without `context_length`, so `WindowFor` resolved no window, `DeclareModelWindow` returned immediately on `ctx<=0`, and nothing was written — bili then ran on its fallback window and compression triggered off-target. Entries the gateway leaves unannotated are now filled from the local model table; a routable model whose window stays unknown (a gateway alias such as `gemini-helium`) is not dropped silently to inflate the minimum — the `auto` bound is the smaller of the list minimum and the table's `auto` row, so this machine declares 128000 rather than 1000000, and those models are listed with a note that the bound may be too high. When neither source knows a number, `deploy` prints a warning and names `xylem bili deploy --own --window N` instead of staying silent.
- **The device-login link is https again behind a reverse proxy.** The confirmation page `xylem tui --gateway https://…` printed was always `http://`, because `verificationURI()` looked only at `r.TLS` — nil on the request that reaches Go once the proxy has terminated TLS. The scheme now comes from one place (`internal/httpx.Scheme`): the first value of `X-Forwarded-Proto` (trimmed, lowercased) when it is `http`/`https`, otherwise `r.TLS`, otherwise `http`; values like `ftp`, `ws` or an empty string are never pasted into a URL. `gatewayOrigin()` (the `/install` script's origin) uses the same helper, and the second implementation is gone.
- **`xylem tui` no longer exits when the client directory cannot be written.** Failing to store the gateway address in `tui-gateway` (the directory belongs to another user, is a read-only mount, or is a container volume) used to abort the command with `permission denied`, both for `--gateway` and for an address typed into the address box. It now prints one warning and uses that address for this run; an empty or non-http(s) address is still refused and nothing is written.
- **OpenAI-shaped cache fields in `/v1/chat/completions` usage.** Non-stream responses carried the cache hit only in a top-level `cached_tokens`, while the OpenAI shape puts it in `prompt_tokens_details.cached_tokens`; a downstream that reads only the latter (billion-context's cache-hit rate is exactly that) saw null. Both are emitted now: the top-level `cached_tokens` stays, `prompt_tokens_details.cached_tokens` carries the real number, and a non-zero `cache_write_tokens` is put in `prompt_tokens_details` as well. `ChatResponse` and the stream chunk share one serialisation (`core.Usage.MarshalJSON`).
- **Usage frames for streamed `/v1/chat/completions`, on `stream_options.include_usage`.** Streams used to send no usage at all, dropping the counts the upstream's content-less final frame had already reported. When the client asks with `stream_options.include_usage=true` the gateway now emits one extra frame with `choices: []` after the `finish_reason` frame and before `[DONE]` (`prompt_tokens` / `completion_tokens` / `total_tokens` / `prompt_tokens_details.cached_tokens`), and sends nothing when it is not asked for. The upstream request always carries `stream_options.include_usage=true` regardless of what the client wanted, and the counts are accumulated with `core.MergeUsage` before they are written out. The one-shot fallback (`streamFallback`) hands the whole answer's counts to `Finish` instead of dropping them. The Anthropic `/v1/messages` usage shape is unchanged.
- **Cache tokens in the Responses stream's `response.completed`.** It now matches the one-shot `/v1/responses`: the cache hit is reported as the OpenAI-shaped `input_tokens_details.cached_tokens`, never as Anthropic's `cache_read_input_tokens`. The `cached_in` / `cache_write` values in `stats.jsonl` are unchanged.

## [2.10.2] - 2026-12-15

### Added
- **The CLI can start the gateway in the background.** `xylem gateway [--addr :10178]` starts the same server as `xylem serve`, detaches it, then prints the listen address, the child pid and the log path and returns. The process it started is recorded in `gateway-run.json` in the config directory, and output is appended to `gateway.log` (mode 0600). If the port is taken, the command exits with an error and does not signal any other process. `xylem serve` still runs in the foreground and writes no run state.
- **`xylem docker` starts from a local image.** `xylem docker` and `xylem gateway docker` run `docker run -d` and return. The container is named `xylem-gateway` and labeled `xylem.gateway=1`. If the port is taken or that name already exists, the command exits without stopping or removing anything. The names `xylem-gateway-gateway-1`, `xylem-gateway-surrealdb-1` and `xylem-kq-db` are refused.
- **`xylem update` can name a version and restart the recorded gateway.** `update` and `upgrade` do the same thing. With no arguments, a newer release is downloaded and the one gateway still running from the recorded state is restarted; if this binary is already current, nothing is downloaded and nothing is restarted. `xylem update gateway` brings the binary up to the latest release (no download when it is already current) and then restarts that gateway anyway. A version is accepted only as `2.10.2` or `v2.10.2`, in either order with `gateway`. An older version is refused: no download, no restart. With no state, a mismatch, or a gateway that is not running, only the binary is handled. The command does not start a gateway that was not running, and it does not touch other containers. A local restart signals only the process that matched this run; a container restart rebuilds only the container labeled `xylem.gateway=1`. On Windows the command line cannot be read, so a process is never stopped by pid.
- **The TUI remembers the gateway address, and the address box accepts paste.** `xylem tui --gateway` given once stores the normalized http/https address in `tui-gateway` in the config directory (mode 0600). That file is not `config.json` and not `credentials.json`. Startup prints the address in use. The next run can omit `--gateway` and reads the file; specifying it again replaces it. The address box accepts paste: newlines and control characters are removed and the text is shown immediately, and Enter is what connects. Enter on a new valid address stores it too. Enter on an empty field still uses the current default and does not store that default. When nothing was ever specified, the address is `XYLEM_GATEWAY_URL` or `http://127.0.0.1:10178`, and that default is not stored. An empty address, or one that is not http/https, is not stored and the TUI does not open. A failed connection does not erase the last valid address. The environment variable does not replace a remembered address. `login`, `setup` and `status` do not use this file.

### Changed
- **The install script's `gateway` returns after a background start, and accepts `update`** (`scripts/install.sh`, `scripts/install.ps1`). `gateway` now runs `xylem gateway` and returns, instead of holding the terminal. `docker` now runs `xylem docker`. A new positional word `update` combines with a version and with `gateway`: after that CLI version is installed, the script runs `xylem update gateway` and passes the version when one was given. `update` cannot be combined with `docker`. With none of `gateway`, `docker` or `update`, the script still only installs the CLI. `XYLEM_INSTALL_DRY_RUN=1` still exits before any download or docker command.

### Fixed
- **A Gitee release can be created.** `scripts/upload-release.sh` sends `target_commitish` when it creates the Gitee release, and it takes the notes from the `## [version]` heading in the changelog. The mirror syncs the code and tags before it uploads artifacts.

## [2.10.1] - 2026-12-15

### Added
- **The install script can start the gateway** (`scripts/install.sh`, `scripts/install.ps1`): positional words `gateway` and `docker` combine with `--repo` and a `vX.Y.Z` version in any order. With neither word, the script still only installs the CLI and prints `xylem serve` / `tui` / `status`. `gateway` then runs `xylem serve` in the foreground (host port `XYLEM_PORT`, default 10178; data directory `XYLEM_HOME`, default `~/.xylem`). `docker`, or `gateway docker`, installs the host CLI and then runs the gateway in Docker: it downloads the Linux release archive for this machine's architecture, writes a temporary Alpine Dockerfile that only copies that binary, and `docker build`s / `docker run -d`s it locally (the container listens on 10178, the data directory is mounted at `/home/xylem/.xylem` with `HOME` and `XYLEM_CONFIG_DIR` set there; Linux and macOS run as the host uid:gid). The local tag defaults to `xylem-gateway:stable` (`XYLEM_IMAGE` overrides it). No clone, no compile, no push. If the host port is taken, the script names that port and exits without stopping or removing containers. On Windows, if a POSIX uid/gid is not available, the script says so and does not invent one. `XYLEM_INSTALL_DRY_RUN=1` exits after parsing arguments.

### Removed
- **Execution trajectories and the knowledge base are gone.** The gateway no longer writes `trajectory.jsonl`, backfills `step_event`, or trims that file by `retention_days` at startup. `POST /api/knowledge/query` and the pre-request injection of past fixes are gone too. A leftover `trajectory` or `knowledge` section in an old config is ignored on load and dropped on the next save; it does not stop startup.
- **SurrealDB is gone.** Config, the request ledger and cooldown now use local files only (`config.json`, `stats.jsonl`, cooldown). A leftover `storage.surrealdb` section in an old file is ignored on load and dropped on the next save; it does not stop startup. Device-login tokens are written to `auth_tokens.json` in the config directory (mode 0600), so the console can still list and revoke them after a restart.
- **The toolkit is gone.** `/api/toolkit`, `/api/toolkit/upload`, `/api/toolkit/sync`, `/api/toolkit/{name}`, `/api/route` and the `xylem toolkit` CLI are no longer provided. The console settings page no longer shows a toolkit section.

## [2.10.0] - 2026-12-13

### Added
- **Upstream calls carry the project identity and enter provider attribution**: every provider request (OpenAI-compatible, Anthropic, both streaming paths) sends `HTTP-Referer: https://github.com/eomecon/xylem`, `X-OpenRouter-Title: xylem` (the current header name, with `X-Title` kept for compatibility) and `X-OpenRouter-Categories: cli-agent,programming-app`. No `X-OpenRouter-App-Visibility` is sent, so OpenRouter creates a **public** app page for xylem and counts its traffic in the rankings. The gateway **overwrites** client-supplied values: the gateway is the app making the call and a client must not be able to claim the traffic (non-attribution pass-through headers still reach the provider).
- **`User-Agent` now carries the version**: `xylem-gateway/<version>`, injected at link time through the new `internal/version` package — providers identify integrations by that string in support and usage views.
- **Cache hits split by provider and model**: `/api/stats` gains `cache_by_provider` / `cache_by_model` — requests, hit requests, cache reads, cache writes, prompt tokens and hit rate per provider and per model. Clicking the "Cache hits" overview card opens a modal with the two tabs; a hit rate below 30% is red, below 60% yellow.
- **"Recent tokens" detail modal**: clicking the tokens overview card shows input / output / total and share, split by provider and by model, instead of a single number.

### Changed
- **The stats page is one dashboard**: the wall of cards became a single panel divided by whitespace only — six borderless KPI cells, a single hairline under table headers, and the same treatment on the providers and settings pages (columns collapse at ≤1200 / ≤700), so small and large screens look alike.
- **The sidebar starts collapsed**: at every width, first visit is a 64px icon rail; the toggle expands it to 240px and the choice is remembered (`localStorage.xylem.sidebar`), with `title` labels while collapsed.

### Fixed
- **Polling rebuilt the cards**: overview cards, recent requests, intents and client chips now update in place — DOM is written only when a value changes and rows / chips are reused by key, instead of `innerHTML` rebuilding on each poll.
- **Reloading jumped to the first menu and back**: the first-frame inline script now lights both the content view and the sidebar highlight, removing the `setTimeout` initialisation and the hard-coded `active` in the markup.
- **English labels reverted to Chinese after a poll**: card labels and subtitles go through `tr()`, and composed strings (last N requests, cached X / Y) are built in the current language.
- **Streamed answers rendered twice**: closing a stream (`ChatStream` / `AnthropicStream` / `ResponsesStream`) is now idempotent — the closing frames (`[DONE]` / `message_stop` / `response.completed`) are written once; and the `ErrNotStreamable` fallback only closes the stream when a chunk already reached the client instead of replaying the whole answer.
- **Loop breaker false positives killed normal turns**: four bugs that let the synthetic breaker response overwrite real conversation — ① `extractToolCalls` no longer scans backwards past assistant messages without tool calls, so a plain text turn correctly resets the counter; ② the cooldown only intercepts requests with the same signature, different content passes through; ③ the feature hash now uses the full first user message (no more 200-char truncation), reducing counter collisions between different sessions; ④ retry detection: byte-identical request resubmissions no longer advance the loop counter, so client retries are not mistaken for a loop.

## [2.9.0] - 2026-12-13

### Changed
- **The v2.9.0 features ship on by default**: prompt caching, the runaway-loop breaker, trajectory capture, knowledge-base injection and the SurrealDB projection no longer need opting in — write an explicit `false` (`trajectory.enable`, `storage.surrealdb.enable`, `cache.mode: "off"`, …) to turn one off. An omitted `enable` means on; an explicit `false` is preserved through `GET`/`PUT /api/config` and the config file instead of being flattened back by the default.
- **A missing or unreachable SurrealDB degrades instead of failing**: the gateway logs one warning and keeps serving on the file ledger. An authentication failure is fatal *only* when `storage.surrealdb.enable: true` was written explicitly — there the typo is the operator's and is reported — while a default-on gateway (no `enable` in the file) warns and falls back, so a machine that never asked for the database still starts.
- **`trajectory.retention_days` now actually applies**: `~/.xylem/trajectory.jsonl` is trimmed at startup — rows older than the window (default 14 days) and unparsable rows are dropped, and past 64 MiB the oldest records go first. The rewrite is atomic (temp file + rename) and a repeated startup rewrites nothing.

## [2.8.0] - 2026-12-12

### Changed
- **Console is now a left-sidebar admin panel**: the top navigation bar became a left sidebar; configuration and data are split into three views — Providers & Models (config), Request Stats (data), Settings (platform key, toolkit). The sidebar collapses to icons on narrow screens.
- **Request Stats switched to a two-column layout**: the six overview cards span the full width on top; below them the left column holds the stat breakdowns and the right column keeps the widened "Recent requests" card, sticky while scrolling so it is visible without scrolling to the bottom.
- **"Fallback & failure reasons" simplified**: the outer card is gone and its four summary cards sit bare in one row (their descriptions moved into a hover tooltip; the question-mark cursor is removed). The failure-reason, recent-fallback and budget tables are kept in a separate "Fallback details" card.
- **Light/dark theme switch**: sun/moon toggle at the bottom-left, persisted in `localStorage`, following the system preference on first visit, with a full light palette. GitHub icon added at the bottom-left.
- **Install script rewritten with mink-style usage** (`scripts/install.sh`): POSIX `sh` (`| sh` and `| bash` both work), a positional version arg `sh -s -- vX.Y.Z`, env vars `XYLEM_VERSION` / `XYLEM_INSTALL_DIR` / `XYLEM_BASE_URL` (mirror, requires a version) / `XYLEM_REPO`; installs to `/usr/local/bin` by default (`~/.local/bin` when not writable); resolves `latest` via the `/releases/latest` redirect; checksum verification kept.
- **One-line install block on the landing page**: the `/ui/` hero now shows the `curl | sh` command plus pinned-version / custom-directory / Windows hints.
- **Landing page and console split**: `/ui/` is the landing page; the console moved to `/ui/console/`.
- **Make collapsed to a 2×2 entry matrix**: dev/stable × local/docker; the production compose only consumes an image and no longer builds.

### Fixed
- **XYLEM_HOME priority fixed**: `ConfigDir()` / `modelspec.LocalPath()` moved `XYLEM_HOME` ahead of `UserHomeDir()`, so `make dev`'s isolated directory (`~/.xylem-verify`) actually takes effect and no longer reads the production `~/.xylem` (permission denied).
- **Grayish-white haze on buttons in dark mode**: added the legacy class names `.small` / `.ghost` / `.danger` / `.primary` used by the dynamic buttons in app.js and reset the `.btn` base background, removing the browser default light-gray fill.

## [2.7.0] - 2026-12-12
- **Console: edit providers and test connections**: new `PUT /api/providers/{name}` replaces a provider's configuration wholesale, and `POST /api/providers/{name}/test` sends a minimal request to verify connectivity (without polluting health/cooldown stats). The provider card gains an "Edit" button, and the edit form gains a "Test connection" button.

### Fixed
- **401/403 now triggers rerouting**: new `auth_failed` failure category — 401/403 (without a
  quota phrase) no longer fall into `client_error` and return immediately; instead the request
  moves to the next provider with a different key (#40)

## [2.6.0] - 2026-12-11

### Changed
- **Production compose uses the image only, no longer builds**: the gateway service in
  `docker-compose.yml` switches from `build:` to `image: ${XYLEM_IMAGE:-xylem-gateway:${VERSION:-dev}}`,
  so `docker compose up` never rebuilds; building moves to the `docker-compose.build.yml` overlay.
  `make docker` still builds locally and starts; new `make docker-build` builds without starting
  (first step of #33)
- **Ports and container names parameterised**: gateway port `XYLEM_PORT` (default 10178), SurrealDB
  port `XYLEM_SURREAL_PORT` (default 20202); fixed `container_name` removed from both services
  (container names are global, two compose projects would collide)
- **`.env.example` documents the environment variables**: `VERSION`, `XYLEM_IMAGE`, `XYLEM_PORT`,
  `XYLEM_SURREAL_PORT`, `XYLEM_HOME`, each with a one-line note on production vs verification values

### Added
- **Failure-aware rerouting**: when an upstream refuses to serve, the request moves to the next one
  inside the same turn instead of handing the client a generic error. Classification lives in one
  function (`internal/core/fallback.go`): 429 rate limits, 402/`insufficient_quota`, 503/529
  `at capacity`/`overloaded`, other 5xx, connection and timeout failures all reroute; 400/401/403/
  404/413/422 — the request's own problem — are returned unchanged. At most 2 reroutes per request
  (`routing.fallback.max_reroutes`), each upstream is tried once, and when everything fails the
  client gets the **last upstream's own status and body** (no longer flattened into a 500). A
  streamed request reroutes only before the first chunk reaches the client — after that the error
  is handed over, never replayed. Every `stats.jsonl` record gains a `fallback` field (attempts,
  reason enum, final target), `GET /api/fallback` aggregates it, and the console's Requests page
  has a new "reroutes and failure reasons" card
- **Token allowances (estimated, optional)**: `providers[]` / `models[]` accept
  `daily_token_limit` and `monthly_token_limit`. When set, the estimated usage becomes the first
  ordering constraint (over-allowance candidates move behind, never dropped). The numbers are
  estimates — no vendor exposes a real balance API, which the code comments, i18n strings and
  console all say
- **`GET /api/fallback`**: reroute counts by failure reason and by target upstream, the latest
  rerouted requests, and the estimated allowances
- **`make verify` runs the full acceptance pipeline in one command**: build → start verify stack
  (ports 10179/20203, isolated project name `xylem-verify`) → wait healthy (up to 60s, 10 curl
  attempts) → smoke test (`/health` + `/v1/models`) → tear down (`down` without `-v`). Any step
  failing exits 1 and a `trap` guarantees the verify stack is brought down; a health-check failure
  prints the last 30 lines of the gateway log for debugging
- **`docs/dev/environments.md`**: practical guide to the three environments (dev / verify / prod) —
  commands, ports, data directories, where the image tag comes from, when to use each, and how a
  verified image is promoted to production
- **`xylem agent init`**: the first slice of superagent P0. After the device-code flow
  (`POST /api/auth/device` → approve in the browser → poll `POST /api/auth/device/token`) it writes
  the gateway address and the gateway-issued device token to `~/.xylem/agent.yaml` (0600, atomic).
  An existing file is never overwritten without `--force`, and the refusal happens before a device
  code is requested; polling is bounded (5m by default, never beyond the device code lifetime)
- **Vendor credentials are rejected at load time**: an `agent.yaml` that carries a field named
  `api_key` / `secret` or a value with the `sk-` prefix (nested maps and lists included) fails to
  load — an agent holds only a gateway token
- `xylem agent` (singular, the superagent itself) and `xylem agents` (plural, detection and install
  of third-party coding agents) are two commands; the latter is unchanged

### Fixed
- **A cooling model is no longer tried first on every request**: when every enabled model of a
  provider is cooling down, that provider now moves behind the ready ones (the `preferHealthy`
  order is healthy+ready → degraded+ready → healthy+cooling → degraded+cooling) and the provider
  attempt order in `HandleWithFallback` / `StreamWithFallback` follows the same rule. Before this,
  cooldown only reordered models within one provider, so a provider cooling from 429s was still hit
  first on every request and each hit pushed its cooldown back to two hours — it never expired. When
  every provider is cooling the configured order is kept, so the first provider is still attempted
  and its real upstream error reaches the client instead of "no available models"

## [v2.5.1.0] - 2026-12-10

### Added
- **Toolkit format migrated to .xskill**: designed xylem-skill v1 (JSON header + fenced
  sections, each with its own hash). `toolkit/` fully migrated: 8 skills converted from
  `catalog.json` + `<name>/SKILL.md` to `<name>.xskill`. Spec: `docs/design/toolkit-format.md`,
  implementation: `internal/skillfile`
- **Cross-repository include**: syntax `[source!]skill#section`, one level only (no recursion),
  content fetched via `Resolver` interface (format layer has no network code)
- **Device code login**: device code flow, tokens stored as SHA-256 in `auth_token` table,
  90-day expiry
- **Database authoritative for toolkit bodies**: `toolkit_skill` table stores body, loaded on
  demand; files are import source / fallback read path
- **sync imports even when git fails**: read-only mount is a normal deployment; git failures
  become warnings, local `.xskill` files still imported
- **Single-skill endpoint supports If-None-Match → 304**: 7 KB skills re-downloaded every task
  was not worth it
- **CLI migration entry**: `xylem toolkit convert <dir> [--write] [--prune]`, dry run by default

### Changed
- sha256 semantics unified to "served content (body)" hash, not container file hash (only this
  value is reproducible under both database and file paths)
- `POST /api/toolkit/sync` imports even when git fails (read-only mount is a normal deployment)
- toolkit subcommand sets `DisableFlagParsing`; otherwise cobra rejects `--write` as an unknown
  flag before `RunToolkit` sees it

## [v2.5.0.0] - 2026-12-09

### Added
- **TUI supports remote gateway**: `xylem tui --gateway http://host:10178` explicitly targets
  a remote gateway; when the default `127.0.0.1:10178` is unreachable, the TUI prompts for an
  address instead of exiting. `ConnectError` distinguishes transport failures (dial/timeout)
  from HTTP errors (401/500): the former enters the prompt, the latter follows the existing path
- **SurrealDB projection skeleton**: `internal/store` package with Sink interface
  (Ping/UpsertBatch/Close) + SurrealDB implementation + Fake test double. `storage.surrealdb`
  config section (enable/endpoint/namespace/database/retention_days etc.); credentials read
  only from `XYLEM_SURREAL_USER/PASS` env vars, never in the config file. `store.Open()` has
  three return shapes: `(nil, nil)` = disabled or DB unreachable (degraded); `(nil, err)` =
  auth failure (config mistake that won't self-heal, fatal at startup). recordID uses content
  hash for idempotent re-push. Design doc: `docs/design/surrealdb-integration.md`, startup
  guide: `docs/guide/surrealdb.md`
- **Deterministic scoring for `/api/route`**: no more full-catalog response for every input.
  Skills are scored by trigger(3.0) / name(2.0) / domain(1.5) / action(1.5) / tag(1.0) /
  long description words(0.5); hits return score-descending, a total miss falls back to the
  full catalog. Each candidate carries `score` and `reason` (e.g. `trigger:<keyword>`) so ranking
  is auditable. `top_n` in the request body caps the list; ties break on skill name so the
  candidate order never drifts for the same input. ASCII keywords match whole words only
  (`fix` does not hit `fixture`), CJK falls back to substring. Measured on 12 typical inputs:
  9/10 top-1 hits, p50 latency 0.8ms, zero token cost
- **Toolkit system**: `GET /api/toolkit` serves the skill catalog with ETag caching (304 on
  unchanged), `GET /api/toolkit/{name}` serves a single SKILL.md with sha256 verification,
  `POST /api/toolkit/upload` imports a catalog.json or a single SKILL.md offline, and
  `POST /api/toolkit/sync` clones/pulls the latest skills from the xylem-toolkit repo
- **Console "Toolkit" view**: skill cards (name / description / domain / triggers) with
  GitHub-sync and offline-import buttons; the 1871-line single-file index.html is split into
  style.css / app.js / index.html
- **CLI `xylem toolkit`**: `list` / `sync` / `import <file>` / `show <name>` via the gateway API

### Fixed
- **`Retry-After` never took effect**: `extractRetryAfter` was a TODO-only stub returning 0,
  so a 429 fell back to the cooldown ladder instead of the upstream's own recovery time. It could
  not have worked anyway: `upstreamError()` built `UpstreamError` from status and body alone,
  dropping `resp.Header`. `UpstreamError` now carries `Header`, and `extractRetryAfter` reads the
  HTTP header first (both delta-seconds and HTTP-date wire forms), then falls back to the error
  body's `retry_after` / `resets_in` / `reset_after` / `reset_at` fields. The value is clamped to
  1 hour so a broken upstream answering `Retry-After: 86400` cannot park a model for a day
- **Data race on the global `registry` pointer**: `InitRegistry` / `CurrentRegistry` read and wrote
  the package-level pointer unlocked, and `stats.go` read it directly. A `sync.RWMutex` now guards
  it; the lazy load runs outside the lock (it touches the filesystem, and holding the write lock
  would serialize every reader behind one disk read) and installs first-come-first-served so a
  racing lazy load cannot clobber `InitRegistry`. Stats snapshots use the new `loadRegistry()`,
  which preserves the old "skip if not installed" semantics without faulting the config in
- **Accidental embedded repo**: `xylem toolkit sync` clones xylem-toolkit into `./toolkit`,
  which was once committed as a gitlink; removed from the index and added to `.gitignore`

## [2.4.0.1] - 2026-12-08

### Fixed
- **`/v1/responses` streaming had an empty `response.completed.output`**: `ResponsesStream.Finish()`
  hardcoded an empty output array — text deltas were sent as `output_text.delta` events but never
  accumulated, so done events and completed.output were always empty. Codex CLI reads the final text
  from completed.output, which rendered as an empty reply on the streaming path
- **Tool calls were never closed**: the `function_call_arguments.done` event was missing and
  `completed.output` contained no function_call items. Both events existed in v2.1.0's
  `writeResponsesSSE` and were lost when v2.3.0 switched to real streaming

## [2.4.0.0] - 2026-12-08

### Added
- **Per-model tiered cooldown**: a model that keeps failing is moved to the back of the candidate
  list for a while, with tiers 1m / 5m / 10m / 30m / 60m / 90m / 120m, and steps back down tier by
  tier once it recovers — so a broken model stops slowing every request down. Cooling-down models are
  **never dropped**: when everything is cooling, the error passes through
- 3 consecutive failures step up a tier, 3 consecutive successes step down; hard errors
  (401 / 403 / 429 / 402) step up immediately without waiting for samples
- Cooldown state is persisted to `~/.xylem/cooldown.json` (atomic write) and survives restarts —
  a restart no longer makes the gateway retry a model it just marked as unusable
- The console's "Model health" table gains a "Cooldown" column showing the tier and remaining time
- A `routing.cooldown` config section tunes the tiers and thresholds; defaults apply when omitted

## [2.3.0.0] - 2026-12-07

### Added
- All three entries now support **real streaming**: with `stream: true` the gateway asks the upstream
  for SSE, parses it chunk by chunk, re-frames each chunk for the client's protocol and flushes it
  right away. Before, `/v1/chat/completions` fetched the whole answer and chunked it afterwards, and
  `/v1/messages` ignored the `stream` field and returned one body — so the first-token latency was
  the latency of the entire answer, which hurts most on long answers
- Two upstream dialects are supported (the OpenAI `data:` frames and the Anthropic named events),
  both parsed into a protocol-neutral `core.Chunk`; three client dialects are written back out
  (`chat.completion.chunk`, the Anthropic event sequence, the Responses event sequence)
- Tool call arguments are passed through as they arrive: the upstream splits the JSON into
  fragments and the client concatenates them per index

### Fixed
- `/v1/messages` now honours the `stream` field the client sends. Claude Code always asks for a
  stream; the gateway used to answer with one body, which the client accepted but without the
  first-token latency
- A streaming request now carries `tools` and `tool_choice`, so tool calls survive the streaming
  path too

### Changed
- An upstream that cannot stream falls back to the one-shot call and the answer is replayed as
  frames: the client still gets a valid stream, only the first-token latency is back to that of
  the complete answer
- After the first chunk has been delivered a failure no longer fails over to the next provider (the
  client already saw part of the answer, and replaying it would duplicate the text); failures before
  the first chunk still fail over in provider order

## [2.2.0.0] - 2026-12-07

Known tech debt cleared: the stats ledger no longer grows without bound, downloads are verified
against the published checksums, the toolchain is pinned to the release that fixes the stdlib
vulnerabilities, versioning is four-part, and the protocol/config regression net is in place.

### Added
- Versioning is now four-part `MAJOR.MINOR.PATCH.BUILD` (e.g. `v2.2.0.0`): the first three segments
  follow SemVer, the fourth is a build segment for changes that do not deserve their own release
  (dependency bumps, CI, docs). With three segments, a "bump a dependency + fix CI" commit had to
  take a PATCH, squeezing out the fixes users actually feel. See `docs/dev/release.md`

### Fixed
- The `POST /v1/messages` response now carries the `type: "message"` and `role: "assistant"` fields
  the Anthropic Messages shape requires. Claude Code tolerates their absence, strict Anthropic SDK
  clients do not — the response is a valid Messages object now
- `PUT /api/config` answers 400 on a malformed body (was 500), so a bad config from the console no
  longer reads as "the server is broken"; the request body is capped at 16MB (it was a bare
  `io.ReadAll`, so one client could exhaust the process memory)
- The install scripts and `xylem upgrade` now verify the downloaded artifact: `scripts/install.sh`,
  `scripts/install.ps1` and the self-updater all fetch the release's `checksums.txt` and compare
  byte for byte, aborting on a mismatch. The self-updater replaces the running binary, and this
  step did not exist at all before
- `~/.xylem/stats.jsonl` rotates while the process runs: once the appended lines pass 5000 the file
  is rewritten atomically with its tail, and startup reads only the tail instead of the whole file.
  A long-running process no longer leaves an unbounded ledger

### Changed
- `go.mod` pins `toolchain go1.27.4`: the 12 standard library vulnerabilities govulncheck reports
  (net/http, http2, crypto/tls, crypto/x509, mime/multipart) are fixed in that release. Machines on
  an older toolchain download it automatically (`GOTOOLCHAIN=auto`)
- CI gained a `govulncheck` step, so standard library vulnerabilities are no longer caught only when
  someone remembers to run it

### Tests
- The regression net for protocols and config is filled in: `internal/httpapi` from 14% to 70%
  coverage (all three protocol entrypoints, auth, model list shape, config CRUD),
  `internal/protocol` 68% → 87% (Responses entrypoint, SSE event sequence, tool forwarding),
  `internal/core` 78% → 87% (error code mapping, upstream model list, preserving a broken config),
  `internal/i18n`, `internal/install`, `internal/web` from 0% to 80–91%
- New Chinese/English message parity check: both catalogs must carry the same keys and the same
  placeholders, and a missing one fails the build

## [2.1.0] - 2026-12-07

The implementation is back on standard Go, the model list speaks the OpenAI/Anthropic shape, and the
write/decode paths are hardened.

### Changed
- The implementation language moved from XGo back to standard Go: 36 `.xgo` files (8,213 lines)
  compiled after a rename alone; only one untyped list literal, one unused import and 11 `${}`
  string interpolations needed hand edits. Routes moved from 17 `.yap` Classfiles to
  `http.ServeMux` (Go 1.22 `{param}` patterns via `r.PathValue`), with `app/routes_gen.go`
  generated from `routes/routes.json`
- Removed `xgo_autogen.go` (~11k generated lines) plus the `goplus/cobra` and `goplus/yap`
  dependencies. Building no longer needs the xgo toolchain, `make fmt` is plain gofmt, and CI
  drops the "generated files exist" job for a gofmt gate
- Why it was worth it: no autogen after renaming a constant (a stale generated file used to make
  `go vet` report `undefined` in tests), debug line numbers are real again instead of `//line`
  rewrites, and the binary is ~400KB smaller. No user-facing interface change
- Internal de-duplication: the atomic writer (`internal/fsx`), SSE framing (`internal/sse`) and the
  User-Agent rule table each had several copies and now have one; upstream bodies are read whole and
  then unmarshalled, which is ~4x faster than the streaming decoder on the same payload

### Fixed
- `GET /v1/models` now returns the OpenAI/Anthropic shape: `{"object":"list","data":[…],
  "has_more":false}`, each entry carrying `id`, `display_name`, `type` and `context_length`
  (equal to `max_context`), plus `auto` and `xylem-auto-1.1` alias entries whose window is the
  smallest among enabled models (no routing decision can exceed it). This fixes clients such as
  Hermes that probe the endpoint for the context window and used to show auto as their default
  256K; OpenAI and Anthropic SDKs read the same list
- Upstream success bodies are decoded with a 64MB cap (there was none), returning an explicit error
  when exceeded; a second JSON document in the same response is no longer silently accepted
- Config, agent config and `xylem update` writes are all "temp file + rename" now: a process killed
  mid-write no longer leaves a half-written file, config directories are 0700 and files 0600

## [2.0.0] - 2026-12-07

Intent-based selection replaces routing rules: the same candidates score differently per intent,
provider order is drag-and-drop on the provider page, and every pick is auditable in the ledger.

### Added
- Live model health (restored from 0.6.0): the gateway tracks per `provider/model` the request count,
  error count and latency estimate inside the process. A model with at least 5 samples and an error
  rate above 15% is moved behind its healthy siblings **of the same provider** when candidates are
  ranked — reordered only, never dropped, so a full outage still surfaces the upstream error instead
  of a misleading "no available models". Latency never decides health. The console's request-stats
  page gains a “Model health” table and `GET /api/stats` gains a `health` field
  (`requests` / `errors` / `error_rate` / `latency_ms` / `healthy`). Counters live in the process and
  reset on restart.
- Cache hit statistics (restored from 0.6.0): upstream cache hits now survive the protocol bridge —
  OpenAI-compatible `prompt_tokens_details.cached_tokens`, Anthropic `cache_read_input_tokens` and
  DeepSeek `prompt_cache_hit_tokens` are normalised into `usage.cached_tokens` and recorded per request
  as `cached_in` in the ledger. The Anthropic entry point returns `usage.cache_read_input_tokens` /
  `cache_creation_input_tokens` (Claude Code shows cache savings from them) and the Responses entry
  point returns `usage.input_tokens_details.cached_tokens`. The console overview gains a “Cache hits”
  card showing the cached share of recent input tokens, or “–” when the upstream reports none.
  Anthropic upstreams exclude cached reads/creations from `input_tokens`, so the gateway normalises
  the prompt total internally (input + cache_read + cache_creation) and splits it back into
  `input_tokens` (the uncached part) plus `cache_read` on the way out. Without that split Claude Code
  would count the same tokens twice and the hit rate could exceed 100%.

### Changed
- Smart selection is now **intent-driven**: every request is first classified as `chat` / `code` /
  `reasoning` / `long` (tool-carrying turns, code wording, analysis wording, documents above 200KB),
  then scored with a quality band plus cost/latency weights. The band keeps a cheap model from
  displacing a clearly stronger one; both band and weights are overridable per intent via
  `routing.intent`. The class lands in the request ledger (`intent`) and in stats (`by_intent`), and
  the console's request-stats page gains a “By intent” card.
- **Routing rules are gone**: `routing.preference`, `routing.strategy`, `routing.fallback_chain` and
  the console's “Routing” page no longer exist. Provider priority is the `providers` array order in
  the config file, and it is also the failover order; the provider page reorders by dragging a card or
  pressing `↑` `↓`, and models reorder the same way (their order only breaks score ties). A legacy
  `routing.preference_order` is read once for migration and dropped on save.
- Context estimates are now in tokens (characters/4) against `max_context`. Raw characters were used
  before, so a 128k model rejected a request of only ~30k tokens. If every candidate overflows, the
  limit is lifted for one retry instead of failing the turn.
- The console's “Providers & Models” page gains a “How routing works” card listing the default band
  and weights for the four intents.
- Scores are auditable: each request ledger line carries the winning model's breakdown
  (`band_base` / `cost_term` / `latency_term` / `health_penalty` inside `score`, summing to the
  total), and `/api/stats` gains `intent_stats` — per intent requests, errors, input/output tokens,
  cache hits and the average winning score, i.e. every ratio's numerator next to its denominator.
  The console's intent card becomes a table, and the recent-requests route column shows the total
  with the full breakdown on hover, so “why this model” can be checked after the fact.

## [1.0.0] - 2026-12-07

1.0 draws a single line: **nothing is lost at the protocol bridge any more**. Both the Anthropic
`/v1/messages` entry point and the OpenAI-compatible one carry tool calls in and out, reasoning content
flows back to either kind of upstream, and smart selection exposes one readable alias,
`xylem-auto-1.1`, whose window the gateway derives from the routable models instead of faking a native
model ID. Everything below has changed since 0.6.0.

### Changed
- Fixed the Anthropic entry point (`POST /v1/messages`) dropping tools: `tools` / `tool_choice` were
  discarded before the upstream call, so the model never saw the tool schema and could only write the
  call as prose — DeepSeek emits its own `<|DSML|>` markup, which the client then prints as text
  (under Claude Code: "the model typed the Bash command instead of running it"). Tools are now forwarded
  as OpenAI function schemas, `tool_choice` (`auto`/`any`/`tool`/`none`) is mapped, assistant `tool_use`
  and user `tool_result` blocks round-trip as `tool_calls` and `role=tool` messages, and upstream
  `tool_calls` come back as `tool_use` blocks with `stop_reason: tool_use`.
  Verified: Claude Code ran `echo XY-TOOL-OK` through the gateway and returned its real stdout
- Fixed reasoning output being dropped entirely: `reasoning_content` (OpenAI-compatible upstreams) and
  `thinking` blocks (Anthropic upstreams) were neither stored nor forwarded. That meant multi-turn tool
  loops lost the previous turn's chain (deepseek-reasoner requires it back), and a small `max_tokens`
  left the visible answer empty because the budget was spent thinking (`max_tokens=60` returned
  `content:[]`). Reasoning now lands in `Message.ReasoningContent` and is echoed upstream; when there is
  no visible text and no tool call the thinking is returned as a text block (`stop_reason` stays
  `max_tokens`, so the truncation is still visible), and with a real answer the thinking never leaks into
  `content`
- Fixed tool passthrough to `api_type: anthropic` upstreams: the gateway only ever called
  `Chat(ctx, model, messages, …)`, which sends role+content and nothing else, so `tools` and
  `tool_calls` disappeared on that hop — the same tool worked against an OpenAI-compatible upstream and
  was written out as prose against an Anthropic one. Both upstream kinds now implement `ChatWithTools`:
  `tools` are remapped to `{name, description, input_schema}`, `tool_choice` is mapped back, assistant
  `tool_calls` become `tool_use` blocks and `role=tool` becomes `tool_result` blocks (merged into the
  neighbouring user turn and placed first, as Anthropic requires); coming back, `tool_use` becomes
  `tool_calls` and `stop_reason` is normalized to `stop` / `length` / `tool_calls`, with signed
  `thinking` blocks echoed unchanged
- The smart-selection alias moved from `xylem-v1` to `xylem-auto-1.1` (`cli.AutoAlias`): it is what
  `xylem setup` / `xylem tui` write, and `xylem status` now shows the name the user actually picked.
  `xylem setup --agent claude` no longer borrows a native model ID and renames it through
  `modelOverrides`; it writes the alias and sets the window explicitly with
  `CLAUDE_CODE_MAX_CONTEXT_TOKENS` (auto uses the smallest window among the available models, so no
  routing decision can overflow), and stale alias mappings in `modelOverrides` are removed.
  **Not a breaking change**: the gateway treats unknown model names as `auto`, so old configs keep
  working
- The model table is no longer maintained in this repo: `xylem models sync` now pulls
  [models.dev](https://models.dev/api.json), picks one authoritative entry per family (the lab's own entry
  first, otherwise what most gateways agree on) and writes `~/.xylem/models.json`. A new model needs one
  sync — no code change, no rebuild. `--from URL|path` still pins a mirror or snapshot; with no network and
  no table, no window is written
- The console's “Add model” now asks for the model name only: window, output, image support and the
  display name come from the model table; quality / cost / latency moved under “Advanced”. Duplicate
  names and empty names are rejected
- Fix deleting a model whose id contains `/` (e.g. `coding-zhipu/glm-5.3`), which failed with
  `not_found`: deletion is now `DELETE /api/models?provider=&name=`, and the console sends the name as
  is instead of joining `provider/name` into one string and splitting it again
- Provider list now has a fixed order: `GET /api/config` used to iterate the internal map, so the
  order changed on every refresh; it is sorted by name first, making both the console and the
  written config stable
- The route generator is now Go (`tools/genroutes`, standard library only), so the repo contains no
  Python: same behavior and usage (`make gen` / `--check`), and CI plus local runs need only the Go
  toolchain
- The generator now validates `routes/routes.json`: `file` must be a bare name inside `app/` ending in
  `.yap` (a path like `../x.yap` is rejected instead of being written outside the app), duplicate
  `file` entries and two routes collapsing onto one handler type are errors, and `handler` must be an
  exported Go identifier. `--check` runs the same validation, so a bad manifest fails in CI rather
  than inside a generated file at `xgo build` time. The repo root is found by `go.mod` instead of a
  12-level limit
- Fixed: adding the first provider from the console failed on a fresh install (no
  `~/.xylem/config.json` yet). The fallback empty registry carried no config path, so saving failed
  with `rename .tmp: no such file or directory`; it is now bound to the default path, and a missing
  config file no longer prints a warning

### Deprecated
- **0.6.0 is deprecated (2026-12-07)**: the main line was hard-rolled back from `v0.6.0` to `v0.5.0`
  and the 0.6.0 release is marked deprecated — do not install or upgrade to it. Withdrawn: intent-aware
  auto selection (`routing.preference: "intent"`), live model health, the context guard, the
  `/v1/models` window fields, cache-hit stats, and the matching console changes

## [0.5.0] - 2026-12-06

### Added
- Agent install state and one-key install: the TUI shows `✗ not installed` / `↑ vX.Y.Z available` and Enter runs the official installer, then continues to model selection; `xylem agents` reports the same state and `xylem agents --install <id> [--dry-run]` does it headlessly
- Hermes Agent support: `xylem setup --agent hermes` registers `providers.xylem` through `hermes config set` (with `extra_headers.User-Agent: hermes-agent`); the key lives in `$HERMES_HOME/.env`
- Windows support: `xylem_windows_amd64/arm64.tar.gz` assets and `scripts/install.ps1` (installs to `%LOCALAPPDATA%\xylem\bin`, appends it to the user PATH); CI gained a Windows cross-compile job
- `xylem version` offers an update when a newer release exists (Enter downloads and replaces the binary, previous one kept as `.bak-<timestamp>`); `xylem upgrade`, `--check` / `--no-check` / `XYLEM_NO_UPDATE_CHECK`
- Console "Add provider" drawer: the "Get API key ↗" link follows the selected preset (OpenAI / Anthropic / OpenCode) and hides for custom providers

### Changed
- TUI upgraded to Bubble Tea v2 (`charm.land/bubbletea/v2` v2.2.0) and Lip Gloss v2 (`charm.land/lipgloss/v2` v2.1.1): `View()` returns `tea.View`, keys arrive as `tea.KeyPressMsg`
- Client detection now names Hermes Agent / OpenCode / omp (previously the UA's first word or OpenAI SDK)
- Self-update moves the old binary aside before writing on Windows; codex app-server shutdown uses `taskkill`

### Fixed
- Hermes Agent requests showed up as `OpenAI SDK`; they now register a named `providers.xylem` provider with a UA override

## [0.4.0] - 2026-12-06

### Added
- `xylem setup --agent opencode`: writes OpenCode v2 `opencode.json(c)` (`providers.xylem` + `model`); also available in the TUI
- `xylem setup --agent omp`: writes omp `models.yml` (`providers.xylem`) and `config.yml` (`modelRoles.default`)
- `/v1/chat/completions` accepts `stream: true`: wraps the non-streaming upstream result as OpenAI SSE (tool calls and `[DONE]` included), so opencode connects directly
- `message.content` accepts part arrays (`[{"type":"text","text":...}]`), so clients like omp work out of the box

## [0.3.0] - 2026-12-06

### Added
- Chinese/English UI: CLI output, web console and gateway logs support `zh` / `en`, following the system locale by default
- `xylem lang [zh|en]` plus a global `--lang` override; the choice is stored as `language` in `~/.xylem/config.json`
- Language switch moved to the sidebar footer; the console defaults to Chinese and suppresses the browser translate prompt
- Adding a model can pick from the provider's own `/models` list (`GET /api/providers/:name/models`), falling back to manual input
- Request stats persist to `~/.xylem/stats.jsonl`: no reset on restart, trimmed to the latest 2000 lines beyond 5000

### Changed
- The config file is always written with a two-space indent for readable edits and diffs
- "Save config" only appears on the routing page, marking unsaved changes
- Bilingual README / CHANGELOG; docs split into docs/{guide,design,dev,en}
- Source comments are English; removed unreferenced scripts, functions and message keys

## [0.2.0] - 2026-12-06

### Breaking changes
- **Gateway and CLI merged into a single binary `xylem`**: `ai-gateway` is no longer produced
  - Start the gateway: `xylem serve [--addr :10178]`
  - Interactive UI: `xylem tui`; running `xylem` with no arguments prints help
  - Release artifacts are now only `xylem_<os>_<arch>.tar.gz`
- **Go module path** changed to `github.com/eomecon/xylem`

### Added
- Console assets embedded via `go:embed`; `/ui/` no longer depends on the working directory
- Config moved to `~/.xylem/config.json` (dir 0700 / file 0600, legacy `config.json` migrated on first load)
- Stats page shows client type (Claude Code / Codex CLI / curl…), entry protocol, resolved model and latency
- CLI subcommands organized with cobra (`serve` / `tui` / `setup` / `status` / `agents` / `version`)

### Changed
- Layered code: `internal/{core,protocol,httpapi,install,web,cli}`, all implementation in `.xgo`
- yap app consolidated under `app/`; no `.yap` or hand-written `.go` at repo root
- Routes generated from `routes/routes.json` (`scripts/gen_routes.py`, consistency checked in CI)
- Added `AGENTS.md` / `CLAUDE.md` and CI workflows; README rewritten

## [0.1.2] - 2026-12-06

### Fixed
- `xylem version` always printed 0.1.0: version is now injected at build time via `-ldflags "-X main.cliVersion=${tag}"`

## [0.1.1] - 2026-12-06

### Added
- Release also ships the gateway binary `ai-gateway` (darwin/linux × amd64/arm64)
- README: install, run, release and configuration notes

## [0.1.0] - 2026-12-06

### Added
- `xylem` CLI (bubbletea TUI): pick an agent (Claude Code / Codex CLI) and a model, then write the config
- `POST /v1/responses`: OpenAI Responses ↔ Chat bridge with tools, function calls and SSE events
- GitHub Releases artifacts (4 platforms for the CLI) plus one-line install via `curl -fsSL .../install.sh | bash`