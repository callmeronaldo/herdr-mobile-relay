# Conversation source change detection

Recorded conversation files can change without changing the metadata used by
some caches. This revision addresses the reproduced recent-feed, Kimi cache and
single-file snapshot cases within the bounds below. Other paths still need
investigation. A passing file-stamp test alone does not establish that the
phone receives the current history.

## Confirmed issues

- **Pi recorded updates:** the previous `Reader.ChangeToken` combined file
  identity, size, timestamps and a revision based on the first record. A
  same-length rewrite after that record could leave the token unchanged, so the
  250 ms recorded feed did not request a fresh page. A synthetic Pi log
  reproduced this on Linux. This revision checks the newest 256 KiB as well;
  rewrites outside that range can still be missed. Pi's optional live integration
  is a separate update path.
- **Kimi projection cache:** the previous `projectKimiSource` could reuse a
  projection solely because metadata matched. A synthetic journal reproduced a
  cached old message after an equal-length rewrite. This revision checks the
  bounded journal contents before cache reuse, and the recorded-feed token also
  includes those contents. These checks cover completed rewrites before the
  read, not every possible mutation concurrent with the read. No installed Kimi
  runtime was used for the experiment.
- **Indexed snapshots:** the former `validateSnapshotJob` accepted a changed
  captured prefix when its size and timestamps matched, or when a rewrite was
  followed by an append. Both cases were reproduced through synthetic
  single-file snapshot pages; the equal-metadata case used a fixed metadata
  fixture. This revision verifies the captured content on every single-file
  snapshot read. Ordinary appends remain valid. Concurrent mutation during the
  content read is not a guaranteed atomic snapshot. A separate synthetic
  Claude continuation-chain snapshot test reproduced the same equal-metadata
  rewrite being accepted through its metadata fast path; that path is not fixed.
  Neither case has been verified through the phone UI.
- **File-stamp test:** the former `TestSourceStampCompare` expected `ctime` to
  change on every in-place rewrite. Filesystem timestamp resolution does not
  guarantee that. On one Linux 6.8/XFS host, 30 runs failed 20 times in the
  earlier working snapshot and 19 times at baseline `b1ab80117733`. The test now uses
  deterministic metadata fixtures and explicitly covers identical metadata;
  this changes the test, not the semantics of a metadata-only comparison.

A separate `statx` probe on that host saw identical `mtime` and `ctime` across
995 of 1,000 rapid rewrites. These experiments do not establish that any
existing user's session was affected, or predict rates on other hosts.

## Paths needing verification

- Claude chain snapshot validation and the single-read recent projection cache
  have metadata-based reuse paths in addition to footer and range digests. The
  prepared-snapshot equal-metadata rewrite above is confirmed; verify the other
  reuse paths, including writes between background validation and result
  consumption.
- Kimi inferred-session selection caches metadata for state and index files.
  Verify that an equal-metadata edit cannot retain an obsolete session
  selection. SQLite readers also use file metadata and, where available, WAL
  state; their behavior under equal-metadata changes needs separate evidence.

These are code-review risks, not reproduced production incidents. The snapshot
findings above are synthetic validations, not a reproduced phone incident. Do
not infer that every provider or every browsing path is affected in the same way.

## Constraints for a fix

- Compare actual content wherever unchanged metadata alone would authorize a
  cached result or suppress an update. Preserve normal append behavior and
  reject stale cursors when their captured content changes.
- Bound foreground I/O, memory, background concurrency and retained watches.
  Large histories must remain usable; cancellation and shutdown must release
  any new resources. Never alter an agent's journal or log its contents.
- If filesystem notifications are used, account for registration races,
  replacement, overflow, unsupported or remote filesystems, writes not covered
  by the notification mechanism, and loss of the watcher. Unreliable
  notifications cannot serve as proof that content is unchanged.
- Cover same-size rewrites, restored timestamps, replacement, append,
  rewrite-plus-append and concurrent mutation with deterministic tests. Test
  all affected platforms and the 250 ms recorded-feed behavior separately.

An isolated full-file digest prototype illustrates the performance tradeoff:
on the same host, repeated warm reads of a 4.37 MB synthetic Kimi journal rose
from 2.2–3.8 ms to 36–38 ms with SHA-256. Using the already installed BLAKE2b-256
implementation reduced that prototype to 15.6–16.3 ms in three subsequent runs;
it still reads the whole file. These are local synthetic measurements, not
cross-platform performance guarantees. At Kimi's 16 MiB journal limit, the
current 250 ms check reads up to about 64.25 MiB/s per active feed including its
first-record anchor, before page requests; that bandwidth is calculated, not
measured. Budget tests count the extra page-read bytes explicitly.

Single-file snapshot pagination now reads the entire captured prefix for each
page. Its BLAKE2b-256 digest is private to these ephemeral indexes; Claude chain
range evidence continues to use SHA-256. At most two single-file validations run
at once. Further requests receive a retryable busy error; a validation exceeding
15 seconds receives a retryable timeout. Cancellation is checked between reads,
not while an operating-system read itself is blocked. An isolated warm-cache
benchmark on the same host measured a 256 MiB file at 0.43–0.49 seconds with
BLAKE2b-256, compared with 1.11–1.20 seconds with SHA-256. Large or slow files
can therefore make pagination slower or repeatedly time out. These benchmarks
are not real-device or cold-storage measurements.

The range reader now sizes its temporary buffer to the requested range instead
of allocating 256 KiB for every read. On the same host, an isolated short-log
change-token benchmark fell from 249–282 µs and about 264 KiB allocated per
call to 8.9–9.2 µs and 827 bytes. These three-run synthetic measurements include
the raw digest encoding change and do not measure end-to-end feed latency.
