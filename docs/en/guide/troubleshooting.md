# Troubleshooting

## Start here when something goes wrong

Error messages that don't make sense, config changes that don't take effect, agents that won't connect — these usually have a fixed answer. Grouped by scenario: find yours and follow it.

## The gateway won't start

**`config not found`**: the gateway never creates a config on its own.

```bash
mkdir -p ~/.xylem && cp config/example.json ~/.xylem/config.json && chmod 600 ~/.xylem/config.json
```

**Port already in use**: switch ports with `xylem serve --addr :8080`, or find the process holding the port
with `lsof -i :10178`.

## Build

**`compile version mismatch` / GOROOT errors**: a leftover GOROOT from gvm on this machine.

```bash
unset GOROOT
```

**`build output "app" already exists and is a directory`**: `go build ./app` is missing `-o xylem`.

**404 on a new route**: `make gen` wasn't run, so `app/routes_gen.go` has no such route; `make check` reports it
outright.

## Agent onboarding

**Codex TUI reports `model provider "xylem" is no longer configured`**
The long-running `codex app-server` cached the provider list from before the config change.

```bash
pkill -f 'codex app-server'   # then reopen codex
```

`xylem setup --agent codex` already handles this (it sends SIGTERM when it finds an app-server older than the
config change).

**Claude Code says the model is unknown**
Put the alias straight into `ANTHROPIC_MODEL` (`xylem-auto-1.1`) and give the window explicitly with
`CLAUDE_CODE_MAX_CONTEXT_TOKENS`; don't borrow a native model ID and rename it through `modelOverrides` —
`xylem status` then shows a different name, and Claude Code still computes the window by default.
`xylem setup --agent claude` writes both of these and clears the
`modelOverrides: { "claude-sonnet-4-6": "xylem-v1" }` left behind by older versions.

```json
{
  "env": {
    "ANTHROPIC_MODEL": "xylem-auto-1.1",
    "CLAUDE_CODE_MAX_CONTEXT_TOKENS": "128000"
  }
}
```

The gateway treats an unknown model name as `auto`, so the alias can be anything.

**401 responses**: the client sent no device token. Check `Authorization: Bearer <token>` or `X-Api-Key`; the token
comes from `xylem login` (`~/.xylem/credentials.json`); loopback and private-network peers are trusted by default.

## Other

**Numbers on the stats page stop growing**: confirm requests are hitting the port of the running process; stats are
appended to `~/.xylem/stats.jsonl` and restored from it on restart.

**Release installs an old version**: `releases/latest` has CDN delay for a new version; pin it with
`XYLEM_VERSION=vX.Y.Z`.

**Config changed in the console but has no effect**: `PUT /api/config` overwrites the whole config; if the page
loaded stale data, refresh and retry, so an outdated snapshot doesn't overwrite the new config.
