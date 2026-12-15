# Protocol entry

## Why three entrypoints

Claude Code speaks Anthropic, Codex speaks Responses, everything else speaks OpenAI Chat. Offer only one entrypoint and half the agents can't connect.

Xylem offers three entrypoints, unified into one internal structure. Clients don't need to know what's behind — the gateway handles the conversion.

| Entry | Path | Used by | Upstream requirement |
|---|---|---|---|
| OpenAI Chat Completions | `POST /v1/chat/completions` | Cursor, various SDKs, curl | `api_type: openai` |
| Anthropic Messages | `POST /v1/messages` | Claude Code | `api_type: anthropic` or an OpenAI-compatible upstream; tools / tool_use supported |
| OpenAI Responses | `POST /v1/responses` | Codex CLI | as above, with tools and SSE supported |

Auxiliary endpoints:

| Method | Path | Description |
|---|---|---|
| GET | `/health` | Health check, returns `{"status":"ok"}` |
| GET | `/v1/models` | Model list, in both OpenAI and Anthropic shapes: `{"object":"list","data":[…],"has_more":false}`. Each item carries `id`/`display_name`/`type` plus `context_length` (= `max_context`), and the list includes two aliases, `auto` and `xylem-auto-1.1`, whose window is the smallest among available models — so a client probing for context size gets the real value instead of its own 256K default |
| GET / PUT | `/api/config` | Read (key masked) / save the full config |
| GET / POST | `/api/providers` | List providers / add one |
| DELETE | `/api/providers/{name}` | Delete a provider |
| GET | `/api/providers/{name}/models` | Read `/models` from the provider itself, for the console dropdown |
| POST | `/api/models` | Add a model |
| DELETE | `/api/models?provider=&name=` | Delete a model (passed as query parameters, since model names may contain `/`) |
| GET | `/api/stats` | Request stats and recent traces |
| GET | `/api/fallback` | Reroute counts and failure reasons (with quota estimate) |
| GET | `/install` | Install script |
| GET | `/download/xylem` | Binary (the executable currently running) |
| GET | `/ui/` | Console |

## Conversion notes

**Anthropic Messages**

- The `system` field is merged into an internal `system` message; `content` accepts either a string or an array of blocks
- `stop_sequences` → `stop`; `max_tokens` is required and passed through
- `tools` entries of `{name, description, input_schema}` → OpenAI `{type:"function", function:{name, description, parameters}}`;
  server-side tools without a `name` (`web_search` and the like) are skipped, and `tool_choice` maps `auto`/`any`/`tool`/`none` to
  `"auto"`/`"required"`/`{"type":"function",...}`/`"none"`
- Multi-turn tools: assistant `tool_use` blocks are rebuilt as `tool_calls`, and user `tool_result` blocks become `role=tool`
  messages (placed before the text within the same turn); `is_error` is prefixed with `[tool error]`
- Return trip: upstream `tool_calls` → `tool_use` blocks (`input` uses the parsed arguments, with invalid JSON degrading to `{}`),
  `finish_reason: tool_calls` → `stop_reason: tool_use`
- `reasoning_content` / `thinking`: when there is body text, thinking stays out of `content` (only the OpenAI entry echoes it back to the client under its original field);
  when the body is empty (`max_tokens` consumed entirely by thinking, where upstreams commonly send `content:""` with `finish_reason=length`), the thinking is returned as a text block
  instead of an empty `content`; no `thinking` block is fabricated, since that requires an upstream signature. `thinking` blocks sent back by the client are returned to the
  upstream as `reasoning_content`, which multi-turn tool calls on reasoning models such as DeepSeek need
- Cross-protocol return trip: an `api_type: anthropic` upstream sends and receives tools just the same — the internal OpenAI-shaped `tools` decode back into
  `{name, description, input_schema}` (a missing `parameters` gets an empty object schema), and `tool_choice` maps back from
  `auto/required/none/named function` → `{type:auto}/{type:any}/{type:none}/{type:tool,name}`; assistant `tool_calls` become `tool_use` blocks,
  `role=tool` becomes a `tool_result` block merged into the adjacent user turn (with `tool_result` placed first in that turn),
  upstream `stop_reason` is normalized to `stop/length/tool_calls/content_filter`, and signed `thinking` blocks are passed back unchanged
- The response is converted back into `content[]` blocks plus `usage.input_tokens / output_tokens`
- Streaming: `/v1/messages` reads `stream` from the client and answers with the Anthropic event sequence
  (`message_start` → `content_block_start` → `content_block_delta` → `content_block_stop`
  → `message_delta` → `message_stop`). Tool calls go through `content_block_start`(type=tool_use)
  → `input_json_delta` → `content_block_stop`

**OpenAI Responses**

- The `developer` role is normalized to `system`
- `function_call` / `function_call_output` in `input` are merged back into Chat `tool_calls` / `tool` messages
- Streaming event sequence: `response.created` → `output_item.added` → `*_delta` → `response.completed`

The unified internal structure lives in `internal/core/chat_types.go`; the protocol layer only maps, and never reimplements routing
logic. `message.content` accepts both a string and an array of `[{"type":"text","text":"..."}]` blocks (text is concatenated,
non-text blocks such as images are currently ignored), so clients like omp can connect directly.

## Streaming

All three entries support `stream: true`, and it is **true streaming**: the gateway requests SSE from the upstream, parses it chunk
by chunk, re-frames it for the client protocol and flushes immediately. Time to first token therefore equals the arrival of the
upstream's first chunk, not the time of the complete answer.

The upstream side speaks two dialects, both parsed first into the protocol-agnostic `core.Chunk` (`internal/core/stream.go`):

- OpenAI-compatible upstreams: `data: {chunk}` frames, terminated by `data: [DONE]`
- Anthropic upstreams: named events (`event: content_block_delta` and so on)

The three client-side frame formats live in `internal/protocol/stream.go`: `ChatStream` (`chat.completion.chunk` +
`data: [DONE]`), `AnthropicStream` (the Anthropic event sequence above), and `ResponsesStream`
(the Responses event sequence).

**Tool-call arguments arrive in fragments**: the upstream splits the arguments into several JSON text pieces, and the client
concatenates them by `index`. The gateway passes them through untouched and does not parse ahead.

**Fallback**: if the upstream does not support streaming (the client for that `api_type` does not implement `core.StreamClient`, or
the upstream answers `stream:true` with a plain JSON body), the gateway falls back to a one-shot call and replays the result as chunks
— the client still receives a valid streaming response, except that time to first token reverts to the time of the complete answer.

**Failure boundary**: once the first chunk has been delivered, the gateway no longer switches provider to retry — the client has
already seen part of the content, and a replay would duplicate text. A failure before the first chunk fails over in provider order as usual.

## Current auth

The three inference entries require a device token (issued by `xylem login`; loopback and private-network
peers are trusted by default):

```text
Authorization: Bearer <token>
# or
X-Api-Key: <token>
```

The platform key in the config file (`api_key`) is deprecated and no longer used for auth.
`/health`, `/v1/models`, `/api/*`, `/ui/`, `/install` and `/download/xylem` are **not** checked.
By default the gateway should listen only on localhost or the internal network.
