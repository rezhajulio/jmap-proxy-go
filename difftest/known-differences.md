# Known differences

Documented, deliberate divergences between this implementation (candidate)
and `jmap-perl` (reference, `jmap.gakoy.com`), found by the Layer 2
differential suite and judged not worth replicating. Each entry names the
case file(s) affected and why the candidate's behavior is preferred.

## `mailbox/get.json`, `mailbox/query_sorted.json`: reference only returns 3 of 6 real IMAP folders

The `martin@agents.usemajordomo.com` account has 6 real folders on
`rootmab.monperrus.net` (confirmed directly via IMAP LIST: INBOX, Sent,
Trash, Archive, Drafts, Junk - Drafts and Junk are IMAP-subscribed).
`jmap.gakoy.com`'s `Mailbox/get` only returns INBOX, Sent, and Trash. This
looks like a stale/incomplete folder sync on the reference deployment
(the same bug class as PR #63 - jmap-perl's IMAP folder discovery), not a
candidate defect: the candidate's LIST-based discovery finds all 6 and
matches direct IMAP inspection. Not fixed here since it's a reference
server / jmap-perl issue, out of this repo's scope; noted for whoever next
touches the `jmap` Dokku deployment's account sync.

## `mailbox/get.json`: `myRights.mayAdmin`

`jmap-perl` includes a `mayAdmin` boolean in `Mailbox.myRights`. RFC 8621
§2 defines exactly nine `myRights` properties (`mayReadItems`,
`mayAddItems`, `mayRemoveItems`, `maySetSeen`, `maySetKeywords`,
`mayCreateChild`, `mayRename`, `mayDelete`, `maySubmit`) and no
`mayAdmin`. Treated as a non-standard jmap-perl extension; not replicated.

## `mailbox/get.json`, `mailbox/query_sorted.json`: `sortOrder` values differ

`sortOrder` is an explicitly implementation-defined display hint (RFC 8621
§2: "the number MUST be an unsigned integer" and nothing more) with no
required cross-server value. jmap-perl's scheme (e.g. Sent and Trash both
`3`) isn't documented; the candidate uses its own scheme (inbox=1,
drafts=10, sent=20, junk=30, trash=40, archive=50, other=1000). Both are
RFC-conformant; literal value parity isn't a correctness requirement.

## `mailbox/query_sorted.json`: reference echoes `filter`/`sort` in the response

`jmap-perl`'s `Mailbox/query` response includes the request's `filter` and
`sort` arguments verbatim. RFC 8620 §5.5 does not include these in the
`Foo/query` response object (only `accountId`, `queryState`,
`canCalculateChanges`, `position`, `ids`, and optionally `total`/`limit`).
Not replicated; a spec-conformant client must ignore unknown response
properties regardless.

## `mailbox/query_sorted.json`: `canCalculateChanges` is `false`, reference says `true`

Accurate for the candidate's current state: there is no persistent
change-log yet (see `internal/store` and the TODO in
`internal/jmapmail/mailbox.go`), so `Mailbox/changes` can only serve the
`sinceState == current` case and returns `cannotCalculateChanges`
otherwise per RFC 8620 §5.2. `canCalculateChanges: false` reflects that
honestly. Revisit once a change log lands and `Mailbox/changes` can serve
arbitrary `sinceState` values.
