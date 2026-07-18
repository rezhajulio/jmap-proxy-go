# jmap-proxy-go

[![CI](https://github.com/monperrus/jmap-proxy-go/actions/workflows/ci.yml/badge.svg)](https://github.com/monperrus/jmap-proxy-go/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/monperrus/jmap-proxy-go.svg)](https://pkg.go.dev/github.com/monperrus/jmap-proxy-go)
[![Go Report Card](https://goreportcard.com/badge/github.com/monperrus/jmap-proxy-go)](https://goreportcard.com/report/github.com/monperrus/jmap-proxy-go)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

**jmap-proxy-go** exposes [JMAP](https://jmap.io/) (RFC 8620 core + RFC 8621
mail) over a plain IMAP + SMTP backend that doesn't speak JMAP natively.

All four milestones — read, write, send, and push/polish — are implemented
and covered by unit tests plus a differential-testing harness (see
[Testing](#testing)) run against a real IMAP+SMTP backend, including a
live end-to-end send test and a live-verified incremental-sync path.

| Area | Status |
|---|---|
| Transport & session (`/session`, `POST /jmap`, method-call batching, result references, `#creationId` substitution) | ✅ |
| Mail read path (`Mailbox/*`, `Email/*`, `Thread/get`) | ✅ |
| Mail write path (`Mailbox/set`, `Email/set`, `Email/import`, `Email/copy`, blob upload/download) | ✅ |
| Send path (`Identity/get`, `EmailSubmission/get`/`set`/`changes`) | ✅ |
| Push & polish (`GET /eventsource`, `*/queryChanges`, `Quota/get`, CONDSTORE incremental sync) | ✅ |

**Scope: Mail only.** No Calendars, no Contacts, no CalDAV/CardDAV, no OAuth
provider flows — one backend type, plain IMAP + SMTP with password auth.

## Quick start

```sh
go build -o jmap-proxy-go ./cmd/jmap-proxy-go

# Register an IMAP+SMTP account. The password is read from stdin so it
# never appears in shell history or a process listing.
echo "$IMAP_PASSWORD" | ./jmap-proxy-go account set \
  -email you@example.com \
  -imap-host imap.example.com -imap-port 993 -imap-security ssl \
  -smtp-host smtp.example.com -smtp-port 465 -smtp-security ssl

./jmap-proxy-go serve -addr :9000 -base-url http://localhost:9000
```

Point any JMAP client at `http://localhost:9000/.well-known/jmap` with Basic
auth (the account email + its IMAP password).

Account credentials are stored AES-256-GCM-encrypted in a local SQLite
database (`account set`/`serve` share a master key file, generated on first
run — see `-master-key-file`).

## Testing

Two complementary layers:

**Unit tests** (`go test ./...`) — no network required, cover the pure
translation logic (folder role inference, MIME body extraction, filter/sort
evaluation, id encoding, the JSON-diff engine itself, ...).

**Differential testing** (`cmd/difftest`) — fires an identical JMAP request
at a reference JMAP server and this implementation, normalizes both
responses (opaque ids, state tokens, timestamps, and Message-ID hostnames
are server-specific and excluded from the comparison), and diffs the rest
structurally. Case files live in `difftest/cases/`, one JMAP request body per
file; cases under `difftest/cases/mutating/` only run with `-mutate` and are
self-cleaning (create, verify, destroy in one batched request).

```sh
go run ./cmd/difftest \
  -reference https://your-reference-jmap-server \
  -candidate http://localhost:9000 \
  -account you@example.com \
  -password-cmd 'your-secret-manager show-password --account you@example.com' \
  ./difftest/cases
```

Any remaining difference after normalization is either a real bug or a
deliberate, documented divergence — see `difftest/known-differences.md`.
`go test ./difftest/...` wires the whole suite into `go test ./...`, but is a
no-op unless `JMAP_DIFFTEST_REFERENCE`/`JMAP_DIFFTEST_CANDIDATE` are set, so
a plain checkout stays green without any live infrastructure.

## Architecture

```
cmd/
  jmap-proxy-go/     main binary
  difftest/          differential-testing CLI
internal/
  jmapserver/        HTTP + JSON-RPC dispatch, session, method-call batching, blobs, SSE
  jmapmail/          Mailbox/Email/Thread/Identity/EmailSubmission/Quota method implementations
  imapsync/          IMAP backend translation (go-imap-based), CONDSTORE incremental fetch
  smtpsync/          SMTP submission client
  store/             SQLite: account config, change log, blobs, mailbox-id mapping, mailbox_sync cache
  credentials/       AES-256-GCM encryption at rest
difftest/
  cases/             one JSON request per file, organized by method
  known-differences.md
```

## Design notes

A few decisions worth knowing about before relying on this:

- **Mailbox ids are stable across renames**; they're minted once and
  persisted, not derived from the current IMAP folder name (RFC 8620 §1.2
  requires ids be immutable — deriving them from a renameable name doesn't
  satisfy that).
- **Email ids are not yet stable across a mailbox rename** (they currently
  encode the containing mailbox name + IMAP UID). Documented, not silently
  broken — see `difftest/known-differences.md`.
- **No cross-mailbox message deduplication**: since a bare IMAP backend has
  no native "one message, many folders" concept, each IMAP copy of a message
  is its own JMAP `Email` object. `Email/set`'s `mailboxIds` patch can add a
  copy to another mailbox but can't remove the mailbox that defines the
  object's own id without breaking that id — that path is rejected rather
  than silently producing a stale id.
- **Incremental sync is CONDSTORE-based, not QRESYNC-based**: each mailbox
  is cached locally (envelope metadata, not body content) keyed by
  UIDVALIDITY; once warm, a re-scan uses `FETCH ... (CHANGEDSINCE
  modseq)` to fetch only what actually changed, plus one cheap `UID
  SEARCH` to detect expunges by set difference. Real QRESYNC would let the
  server report exactly which UIDs vanished instead of that extra search,
  but go-imap/v2's current client API doesn't cleanly expose enabling it
  at SELECT time. A UIDVALIDITY change (mailbox recreated) invalidates the
  cache wholesale rather than trying to reconcile it.
- **`*/queryChanges` uses the RFC's conservative strategy**: there's no
  persisted snapshot of a *previous query's ordering*, so every object
  that changed since `sinceQueryState` is reported as `removed`, and
  whichever of those are still (or newly) in the current result are also
  reported as `added` at their current index — the fallback RFC 8620 §5.6
  explicitly sanctions for servers in this position.
- **State tokens are content hashes**, not monotonic counters, so the same
  token can legitimately recur (e.g. a keyword is set then unset). The
  change log this makes possible for `Foo/changes`/`Foo/queryChanges`
  handles that by preferring the most recent matching transition and
  detecting cycles rather than looping forever - see
  `internal/store/changelog.go`.
- **`GET /eventsource` polls, it doesn't subscribe to IMAP IDLE**: pushes a
  `StateChange` event when a watched type's state changes, checked on a
  fixed cadence, plus `ping` events at the requested interval. Functionally
  push (RFC 8620 doesn't mandate a maximum latency) but not low-latency.
- **One Identity per account, no delayed send**: `Identity` is synthesized
  from the account's own address (a bare IMAP+SMTP backend has no separate
  identity-management concept), and `EmailSubmission/set` sends
  synchronously — `maxDelayedSend` is advertised as 0, and `undoStatus` is
  `final` immediately, never `pending`.

Inspired from  [jmapio/jmap-perl](https://github.com/jmapio/jmap-perl)

## Roadmap

Pull requests welcome. Ideas for what's next:

- [ ] True QRESYNC VANISHED support instead of the UID SEARCH fallback
- [ ] Persist Email identity across a mailbox rename (see Design notes)
- [ ] IMAP IDLE-backed push instead of polling for `GET /eventsource`
- [ ] `EmailSubmission/set` delayed send (`sendAt` in the future)

## Contributing

Issues and PRs welcome. `go build ./... && go vet ./... && go test ./...`
should stay green; CI runs the same. If you're changing translation
behavior (folder roles, id schemes, MIME handling), a differential-test case
file under `difftest/cases/` demonstrating the before/after is the most
convincing kind of evidence.

## License

MIT — see [LICENSE](LICENSE).
