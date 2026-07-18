# jmap-proxy-go

A Go reimplementation of [jmapio/jmap-perl](https://github.com/jmapio/jmap-perl)'s
core role: expose JMAP (RFC 8620/8621) over an IMAP+SMTP backend that doesn't
speak JMAP natively. Motivated by finding two real, non-hypothetical bugs in
jmap-perl in one afternoon of light real-world use
([#63](https://github.com/jmapio/jmap-perl/pull/63),
[#64](https://github.com/jmapio/jmap-perl/pull/64)) and wanting a
memory-safe, easier-to-maintain implementation going forward. See the Go vs
Rust discussion in the `email-control-plane-ai-agent` project history for why
Go: the deciding factor is `emersion/go-imap`'s maturity — it already handles
IMAP4rev1/rev2, CONDSTORE, QRESYNC, IDLE — which de-risks exactly the part of
this project that's actually hard (IMAP-backend translation, not the JMAP
JSON layer).

**Scope for v1: Mail only.** No Calendars, no Contacts, no multi-provider
OAuth (Gmail/Fastmail token flows), no CalDAV/CardDAV. One backend type:
plain IMAP + SMTP with password auth, matching our actual deployment. See
[Non-goals](#non-goals).

## Reference implementation and test fixtures

Everything here is grounded in infrastructure that already exists and is
already verified working — no new servers or accounts to provision.

| Role | Value |
|---|---|
| Reference (oracle) server | `https://jmap.gakoy.com` — jmap-perl, Dokku app `jmap` on `rootmab`, patched with #63 and #64 |
| Reference server source | `github.com/monperrus/jmap-perl`, branch `fixes` |
| Test backend (IMAP+SMTP) | `rootmab.monperrus.net` — poste.io (Haraka + Dovecot) |
| Test account | `martin@agents.usemajordomo.com` — IMAP 993/SSL, SMTP 465/SSL |
| Test account credentials | kuzymail profile `martin@agents.usemajordomo.com`, or `keyring get` per `~/.config/kuzymail/accounts.json` — never hardcode the password in this repo or in test fixtures |
| Safe send-test sink | `monperrus-bot@agents.usemajordomo.com` — a second controlled mailbox already used as the delivery-verification target in `jmap-experiment`'s `test_submit_and_receive_external_email`, verified via `kuzymail sync`/`kuzymail list` |
| RFC conformance suite | `../jmap-experiment` — black-box JMAP Core/Mail test suite (Python stdlib, no deps), already exercised against `jmap.gakoy.com` |

Both the reference server and the test mailbox are real, already-running
infrastructure with real mail in them (6 folders, 1000+ messages as of this
writing) — read-path tests get realistic data for free; write-path tests
must be careful (see below).

## The test loop

Two complementary layers, both driven off the same fixtures above. Neither
requires a mock IMAP server — everything runs against the real backend, which
is the whole point: mocks would hide exactly the kind of server-specific
quirk that caused both jmap-perl bugs.

### Layer 1 — RFC conformance (absolute correctness)

Point `jmap-experiment`'s existing suite at the Go implementation directly:

```sh
cd ../jmap-experiment
export JMAP_SESSION_URL='http://localhost:9000/.well-known/jmap'   # jmap-proxy-go, running locally
export JMAP_USERNAME='martin@agents.usemajordomo.com'
export JMAP_PASSWORD="$(kuzymail secret --profile martin@agents.usemajordomo.com)"  # or keyring
python -m unittest discover -v
```

Read-only by default. Add `JMAP_RUN_MUTATING=1` once `Mailbox/set` and
`Email/set` exist, and `JMAP_RUN_SEND_TEST=1` once `EmailSubmission/set`
exists (sends one real message to `monperrus-bot@agents.usemajordomo.com`
and verifies delivery via `kuzymail`).

This suite doesn't know jmap-perl exists — it validates against the RFC
text. Run it against `jmap.gakoy.com` too, at any time, as a sanity check
that the oracle itself stays green.

### Layer 2 — Differential testing against jmap-perl (behavioral parity)

This is the primary loop, and the reason this plan exists: for every method
implemented, fire the *identical* JMAP request at both servers and diff the
normalized JSON response. A new tool, `cmd/difftest`, in this repo:

```sh
go run ./cmd/difftest \
  -reference https://jmap.gakoy.com \
  -candidate http://localhost:9000 \
  -account martin@agents.usemajordomo.com \
  -password-cmd 'kuzymail secret --profile martin@agents.usemajordomo.com' \
  ./difftest/cases/mailbox_get.json
```

- **Case files** (`difftest/cases/*.json`): one JMAP request body per file,
  organized by method, checked into this repo. Start with read-only methods,
  add mutating cases (wrapped in create+destroy, mirroring
  `jmap-experiment`'s `temporary_mailbox` pattern) once `*/set` exists.
- **Normalization before diff** — exact byte equality is the wrong bar,
  since the two servers mint their own opaque IDs independently:
  - `id`, `blobId`, `threadId`, `mailboxId`, `emailId`, `submissionId`,
    `accountId` → replaced with stable placeholders (`<id:N>`) assigned by
    first-seen order in each response, so structural shape is compared, not
    literal values.
  - `state`, `queryState`, `sessionState` → replaced with `<state>`.
  - Timestamps (`receivedAt`, `sentAt`, `updated`, `created`, etc.) →
    compared for parseability + a max-skew tolerance, not exact equality.
  - `Message-ID` headers containing a hostname → hostname masked.
- **Pass/fail**: after normalization, structural JSON diff. Any remaining
  difference is either a real bug in the candidate or a legitimate,
  documented divergence (record those in `difftest/known-differences.md`
  with a reason — e.g. if we deliberately don't replicate a jmap-perl
  RFC-compliance bug that's still open upstream).
- **Wire into `go test`**: `go test ./difftest/...` runs every case file
  through the harness so `go test ./...` is the single command that gates
  a change — no separate CI step to remember.

### Mutating / send-test safety rules

Same discipline as `jmap-experiment`, reused rather than reinvented:

- Mutating cases only run behind an explicit flag (`-mutate`), never by
  default.
- All created objects (mailboxes, emails, submissions) are named/tagged
  `jmap-proxy-go-difftest-*` and destroyed in a deferred cleanup even on
  assertion failure.
- Send tests go only to `monperrus-bot@agents.usemajordomo.com` and are
  verified received via `kuzymail sync` + `kuzymail list`, matching
  `jmap-experiment`'s existing `test_submit_and_receive_external_email`.
  Never send to a real external recipient from this harness.
- Run mutating/send cases against **both** servers in the same test run so
  a bad candidate can't corrupt the reference account's state relative to
  what the next comparison expects.

## Feature checklist (parity target)

Scoped down from jmap-perl's full roadmap to the Mail-only, single-backend
subset. "Done" means: implemented *and* green in the Layer 2 differential
suite against `jmap.gakoy.com` for that method's case files.

### Milestone 0 — transport & session
- [x] `GET /.well-known/jmap` → 301 → `/session`
- [x] `GET /session` — RFC 8620 session object, Basic auth (decrypt-before-compare — don't reintroduce jmap-perl bug #64)
- [x] `POST /jmap` — method-call batching, result references (`#property` / `resultOf`)
- [x] Request-level errors as RFC 7807 JSON (`notJSON`, `notRequest`, `unknownCapability`)
- [x] `Core/echo`

### Milestone 1 — read path
- [ ] `Mailbox/get`, `Mailbox/query`, `Mailbox/changes`
- [x] `Email/get`, `Email/query` (filters, sort, pagination, `calculateTotal`), `Email/changes`
- [x] `Thread/get`
- [x] IMAP sync engine: LIST/folder mapping with SPECIAL-USE + role inference
      (this is where jmap-perl bug #63 lived — differential-test folder role
      assignment specifically, against every folder in the test account)
- [ ] CONDSTORE/QRESYNC-based incremental sync (`go-imap`'s support) — every
      call currently does a full re-scan; see the `threadGraph`/`loadAllEmails`
      TODOs in `internal/jmapmail`
- [x] MIME parsing → `textBody`, `htmlBody`, `bodyValues`, `preview`,
      `hasAttachment` (raw `bodyStructure` property itself not yet exposed)
- [x] Threading (Message-ID/In-Reply-To grouping; not a full References-header
      walk - see `internal/jmapmail/thread.go`)

### Milestone 2 — write path
- [x] `Mailbox/set` (create/update/destroy, `onDestroyRemoveEmails`)
- [x] `Email/set` (keyword patch, mailboxIds patch limited to adding extra
      mailboxes - see difftest/known-differences.md - and destroy)
- [x] `Email/import`, blob upload/download (`/upload`, `/download`) — **with
      auth**, unlike jmap-perl's flagged gap. (No separate `/raw` endpoint:
      `/download/{accountId}/{blobId}/{name}` already serves an existing
      Email's raw RFC 5322 content when `blobId` is that Email's own id.)
- [x] `Email/copy`

### Milestone 3 — send path
- [ ] `Identity/get`
- [ ] `EmailSubmission/get`, `EmailSubmission/set` (SMTP submission, `onSuccessUpdateEmail`/`onSuccessDestroyEmail`)
- [ ] End-to-end send-test green (via `monperrus-bot@agents.usemajordomo.com`)

### Milestone 4 — push & polish
- [ ] `GET /eventsource` (SSE, RFC 8620 §7.3), correct `{interval:N}` ping payload
- [ ] `*/queryChanges` for Mailbox and Email
- [ ] `Quota/get` (live from IMAP `GETQUOTAROOT`)
- [ ] Credential encryption at rest (AES-256-GCM, matching jmap-perl's `CredentialStore` design — don't ship plaintext passwords in the account DB)

## Non-goals

- Calendars, Contacts, CalDAV/CardDAV — jmap-perl supports these; we don't
  need them for the email control plane.
- OAuth2 provider flows (Gmail, Fastmail) — our backend is plain IMAP+SMTP
  password auth. Revisit only if a future backend needs it.
- JMAP-to-JMAP passthrough — not needed while the backend is poste.io/Dovecot.
- Multi-tenant account signup UI / webmail — this proxy is a control-plane
  component, not a product with end users self-provisioning.

## Architecture sketch

```
cmd/
  jmap-proxy-go/     main binary
  difftest/          differential-testing CLI (Layer 2 above)
internal/
  jmapserver/        HTTP + JSON-RPC dispatch, session, method-call batching
  jmapmail/          Email/Mailbox/Thread/EmailSubmission method implementations
  imapsync/          IMAP backend translation (go-imap-based), the risk area
  store/             local cache (SQLite, mirrors jmap-perl's per-account DB)
  credentials/       encryption at rest
difftest/
  cases/             one JSON request per file, organized by method
  known-differences.md
```

## Repo setup

This directory is currently empty. First commit should be: Go module init,
`cmd/jmap-proxy-go` skeleton that serves a `/session` returning a minimal
RFC 8620-shaped object, and `cmd/difftest` with normalization + diff logic
working end-to-end against two *identical* jmap-perl instances (proving the
harness itself is correct before there's a candidate to test) — then start
on Milestone 0 for real.
