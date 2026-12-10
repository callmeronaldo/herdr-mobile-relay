# Chat-first mobile UI and low-bandwidth networking

This branch builds on Herdr Mobile Relay 0.29.2 (`917f725f2d3ad5912c9542234d68b3a73028f0eb`). It improves the mobile conversation experience on slow links without changing the existing device authorization, end-to-end encryption algorithms, or Tailscale routing.

## Mobile experience

![Chat-first conversation in Nord, Dark and Light themes](../images/chat-first-preview.png)

The screenshot uses a synthetic conversation fixture, not a user's transcript.

- Workspace-grouped session navigation and an attention filter, with the original detailed overview and Terminal still available.
- Chat-first rendering with assistant turn labels, compact tool activity, per-block code copying, incremental Markdown DOM updates, and readable tables on narrow phones.
- A full-width prompt editor above its attachment, command and send controls. Existing input safety, approvals, reader permissions and theme/size preferences are retained.
- Settings loads on demand to reduce the initial download. No new production dependencies.

Existing default-view preferences are preserved. For a Pi agent, select **Settings → Default View → Conversation** and **More → Chat**. Conversation requires a recognized native session. On herdr-core, install the bundled Pi bridge in the appropriate Pi agent directory and run `/reload` in Pi if it is not already installed:

```sh
herdr-mobile-relay pi-commands install ~/.pi/agent
```

Use the actual Pi profile path if it differs; see [Agent directories](agent-directories.md). Agents that lack a structured conversation retain the Terminal fallback.

The visual design draws inspiration from [Open WebUI](https://github.com/open-webui/open-webui), [assistant-ui](https://github.com/assistant-ui/assistant-ui), and [Vercel Chatbot](https://github.com/vercel/ai-chatbot). The implementation uses the project's existing Svelte components and theme tokens, not those projects' code or additional UI frameworks.

## Transport changes

| Change | Behavior |
|---|---|
| Assistant text suffixes | For Pi, clients opt in after a full batch. Strictly appended provisional text is sent as a byte-length-guarded suffix. Committed items, rewrites and resets still use full entries. |
| Continuous conversation subscription | One foreground request receives ordered batches and heartbeats instead of requesting each batch. Discontinuities require a fresh snapshot. |
| Tool summaries | Pi clients can defer large tool payloads. Expanding a tool explicitly retrieves its authorized, scoped snapshot from a bounded LRU cache. |
| Terminal reads | A fingerprint is reused only for the currently held snapshot at the matching line budget; conversation views can subscribe to the existing pane delta stream. |
| Gzip | Large, eligible read-only responses are independently compressed before encryption, only when negotiated and smaller. Credential, handshake, mutation and no-echo terminal payloads are not compressed. |
| Binary E2EE WebSocket | Prefer the existing binary frame encoding when negotiated, with the original JSON/Base64 framing available for older peers. |

The server retains the original full conversation replay journal and authorization checks. Missing baselines or sequence gaps trigger resynchronization. A transport write completing does not guarantee that a phone has consumed or rendered a batch; application-level flow control remains a possible next step.

## Controlled measurements

These are application-level fixtures, not observations from a physical Tailscale or iPhone link. They do not include TCP/TLS/WireGuard/DERP overhead or packet retransmissions.

| Fixture | Baseline | Optimized |
|---|---:|---:|
| 48 KiB incrementally generated Pi reply, estimated encrypted JSON bytes | 3,314,558 B | 204,106 B |
| 16 updates of a tool-heavy conversation, measured Gzip envelope bytes | 289,539 B | 10,447 B |
| Initial web payload, Gzip | 187,210 B (initial optimization candidate) | 170,457 B (final assets 578) |

The final initial-payload budget remains 182,381 B. Text and tool fixture gains depend on content and update frequency; they should not be added together or treated as end-to-end latency improvements.

## Build and verify

Use the pinned versions in [Development](development.md): Go 1.27.3, Node.js 26.13.0, Bun 1.4.4.

```sh
bun install --frozen-lockfile --cwd frontend
make frontend-check
go test -p 4 ./...
make frontend-browser
```

The cross-language offline fixtures can also be run from the root with Node, Go and the installed frontend TypeScript:

```sh
node frontend/tests/offline/network-wire-check.cjs
node frontend/tests/offline/stream-gzip-check.cjs
node frontend/tests/offline/tool-detail-check.cjs
node frontend/tests/offline/pane-stream-check.cjs
node frontend/tests/offline/websocket-codec-check.cjs
```

The measured fixtures reconstructed 211 text batches and 128 tool snapshots exactly. The candidate passed Go package tests, 2,326 frontend unit tests, lint/types/build/size checks, and targeted Chromium browser tests for Chat, tool details, terminal watches and history scrolling. A locally packaged Linux/amd64 candidate also passed its native installation check and relay-hosted HTTPS resource verification. Full Playwright/WebKit coverage, all Go race/deadcode checks, and systematic real-device/slow-network measurements are not claimed complete.

The committed `web/` assets are generated from the final source using the project's release build. This is a source branch, not a published GitHub release. A local install must use a verified complete package built from this branch, not the unrelated upstream 0.29.2 download. See [Updates](updates.md) and [Development](development.md).
