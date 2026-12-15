# Development

## From zero to your first PR

For the full flow, see [workflow](workflow.md) (issue → branch → PR → merge → release). The shortest path is here:

```bash
# 1. Open an issue (state the symptom, the expectation, the scope, the acceptance criteria)
gh issue create --title "fix: high streaming first-token latency" --body-file issue.md --label bug

# 2. Branch (one branch per issue)
git switch -c fix/stream-first-token-latency

# 3. Change code, commit (commit conventions in AGENTS.md)
make check                      # the pre-commit gate
git commit -F commit-msg.txt

# 4. Open the PR (describe why / how you verified it / the blast radius)
gh pr create --title "fix: high streaming first-token latency" --body-file pr.md

# 5. Clean up after the merge
git checkout main && git pull && git branch -d fix/stream-first-token-latency
```

**Always write issue and PR bodies to a file and submit that** (`--body-file`), never inline `-b "…"`:
the body carries code blocks and indentation, and inline quoting mangles it. Same reasoning as `git commit -F`.

## Toolchain

- Go 1.27+
- Python 3 (only for a few scripts)

If gvm or a similar tool is installed, it sets an old `GOROOT`. Run `unset GOROOT` before building.

## Build and run

```bash
unset GOROOT
go build -o xylem ./app
./xylem serve                   # :10178, console at /ui/
```

After a code change, run `go build` directly; there is no generation step. Only when you touch
`routes/routes.json` do you need `make gen` (which regenerates `app/routes_gen.go`).

## Verification checklist

```bash
go run ./tools/genroutes --check
go build ./... && go vet ./... && go test ./...
test -z "$(gofmt -l $(find . -name '*.go' -not -path './.git/*'))"
curl -s localhost:10178/health
curl -s -o /dev/null -w "%{http_code}\n" localhost:10178/ui/
```

When the change involves agent onboarding, also run:

```bash
claude -p "Reply with only two words: received"
codex exec "Reply with only two words: received"
curl -s localhost:10178/api/stats        # the matching record should appear
```

## End-to-end tests (containerized)

The command set above touches the real environment: a real agent writes `~/.claude/settings.json`, the real
gateway uses your real config and real ledger, and a real upstream burns quota. To verify repeatedly without
touching the machine, use the containerized e2e:

```bash
make e2e          # mock upstream: no quota burn, no network access, no host access
```

It puts the gateway, a fake upstream and the assert client on one container network. The assertions cover:

- The gateway forwards the request to the upstream correctly and the answer arrives unchanged
- Streaming frames are present and end cleanly
- **First-token latency**: the fake upstream sleeps 2 seconds before emitting the first chunk, and the client
  must get its first **content-bearing** frame at around 2 seconds, rather than waiting for the whole answer
  (a buffering implementation fails right here)
- **The host is untouched**: after the run, the mtime of the host's agent config files is unchanged

This needs a container runtime. Both podman and docker work; the script picks one that **actually runs**:

```bash
make e2e                      # auto-select
CONTAINER_RUNTIME=docker make e2e   # force one
```

"Available" is not "installed": podman delegates name resolution on its own network to a separate package,
`aardvark-dns`, and some distributions don't ship it (Deepin doesn't). Without it, containers start but can't
resolve each other, and the test reports "the gateway didn't come up" — it looks like a broken gateway, but the
real cause is a missing package. So the check looks for that capability, and falls back to docker when podman
is unusable.

To install podman:

```bash
sudo apt-get install -y podman      # Debian / Ubuntu / Deepin
sudo dnf install -y podman          # Fedora / RHEL
brew install podman && podman machine start   # macOS
```

> **e2e does not go into CI.** It builds images and starts containers, which is heavy and slow for every push,
> and podman's container networking also needs the `aardvark-dns` DNS helper package, which not every runner
> has. Run it on demand: `make e2e` after a feature lands, and add `E2E_AGENT=claude` to test the agent too.
> What CI runs is the unit-test layer (`make check`), with no containers.

Vulnerability scanning is local for the same reason (`make vuln`). govulncheck pulls its toolchain from the
network every time and fails for reasons unrelated to this change — a red CI then can't tell you whether it
is your fault.

### Testing with the agent as well

By default only the gateway is tested. Adding `E2E_AGENT` puts the agent in the container as well — the agent
is exactly the part a host-based test cannot isolate (it writes its own settings and session state). Inside
the container the agent's HOME is its own directory, so the host's `~/.claude` doesn't change by a single byte:

```bash
E2E_AGENT=claude make e2e          # real Claude Code 2.1.339
E2E_AGENT=codex  make e2e          # Codex CLI
```

The agent image is large and slow, so it is off by default — gateway-layer changes are the common case, so run
agent integration on demand.

### Real upstream

Fake upstream by default. Hitting a real upstream requires **explicit credentials** — without them the run is
refused, so you don't burn quota by accident:

```bash
E2E_MODE=real \
E2E_UPSTREAM_URL=https://your-upstream/api \
E2E_UPSTREAM_KEY=sk-... \
E2E_UPSTREAM_MODEL=your-model \
make e2e
```

The key reaches the container only as an environment variable; it is never written into the test config files.

## Adding a routing entry

1. Add an entry to `routes/routes.json`: `method`, `path` (write path parameters as `{name}`), `handler`
   (the function name), `desc` (a one-line description)
2. Implement `func(w http.ResponseWriter, r *http.Request[, params...])` in `internal/httpapi/handlers.go`;
   path parameters are appended to the parameter list in the order the `{name}` placeholders appear
3. Run `make gen` to regenerate `app/routes_gen.go` (one line per route in `mount(mux)`; routes with
   parameters read their values with `r.PathValue` automatically)

The generated file is `app/routes_gen.go`; it only registers routes and calls handlers. Business logic goes in
`internal/httpapi`.

## Code conventions

- Everything is standard Go: run `gofmt` / `go vet` / `go test` directly, there are no language extensions
- Use `fmt.Sprintf` for string building (when you need a literal `${...}`, escape it explicitly or concatenate
  constants)
- Library layers return errors; use `core.BadRequestError{Message: ...}` / `core.NotFoundError{...}`, and
  `core.ErrStatus` decides the status code
- Before committing, confirm the tests haven't dirtied `config.json` and that no key has entered the repository

For the fuller conventions, see [`AGENTS.md`](../../../AGENTS.md).
