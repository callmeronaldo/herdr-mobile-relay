# Relay issues and validation gaps

Investigation snapshot: 2026-12-11. The fixes described here are included in
this revision, but may not be installed on a running relay.

## Conversation history

The investigation, evidence and remaining design constraints are recorded in
[Conversation source change detection](conversation-source-integrity.md).
In particular:

- Single-file indexed snapshots now check their captured content on each page;
  equal-metadata rewrites and rewrite-plus-append were rejected in synthetic
  tests. Concurrent mutation during a read is not guaranteed to be atomic.
  Each page rereads the captured prefix; slow validation can return a retryable
  timeout. A synthetic Claude continuation-chain snapshot still accepted an
  equal-metadata rewrite through its metadata fast path; it is not fixed.
- Pi's recorded feed now checks the most recent 256 KiB as well as its
  first-record anchor. Equal-size changes outside those ranges can still be
  missed; the single-file snapshot check applies when older pages are read.
- Kimi's recorded feed and cached pages now check the bounded journal contents.
  Concurrent writes during a content check and inferred-session selection need
  further investigation. The full-journal check adds local I/O even when idle.
- Claude chain reuse and SQLite change detection have not been qualified for
  every equal-metadata rewrite. No installed Kimi runtime or real iPhone was
  used to verify the history changes.

## Startup and rollback

- This revision finds a compatible Node runtime for a Pi launch when Core's
  `PATH` lacks Node, and reports an agent that exits during startup. The empty
  prompt check waits only 250 ms: an exit after that can still be reported as
  a successful launch. Real iPhone and model interaction remain unverified.
- This revision fixes a non-root service-context check that could prevent the
  previous macOS service from restarting during plugin-update rollback. Shell
  tests exercised a simulated launchd; native macOS rollback is unverified.

## Test environment

- `internal/agentsession/TestHooksLifecycle` creates a fixture requesting mode
  `0640` and later expects exactly that mode. With process umask `077`, the
  fixture is initially created as `0600`, so the test fails even if the hook
  code preserves its mode. The fixture has not been changed.
- With Go 1.27.3 and `GOMAXPROCS=4`, `make go-check` completed the ordinary Go
  tests but its full conversation race-test process hit the default 10-minute
  timeout. With a 20-minute limit the suite finished in 846 seconds, with
  `TestNativeColdOpeningMeasurements/hermes/16384` failing as `query_failed`.
  The isolated subtest failed three times both at baseline `b1ab80117733` and
  in this revision's candidate.
  A synthetic baseline run with diagnostic instrumentation showed the SQLite
  query exceeding Hermes's 10-second deadline under the race detector; two
  ordinary runs completed individual queries in 0.24–0.29 seconds. This is
  not a production-performance qualification or a full-race pass. The test and
  production deadline have not been changed.
- The non-conversation race run also saw
  `TestDatabaseRecordedConversation/mixed-v1` time out waiting for a reset
  after WAL checkpointing. A full `internal/app` race rerun passed at the
  baseline and failed in the candidate; isolated reruns failed once in nine
  candidate runs and passed 19 baseline runs. The SQLite watch and this test
  were not changed by this work, but the cause and ownership are not yet
  established. Do not treat the race suite as passing.
