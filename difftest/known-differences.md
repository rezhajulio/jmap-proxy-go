# Known differences

Documented, deliberate divergences between this implementation (candidate)
and `jmap-perl` (reference, `jmap.gakoy.com`), found by the Layer 2
differential suite and judged not worth replicating. Each entry names the
case file(s) affected and why the candidate's behavior is preferred.

## `mailbox/*.json`, `email/query_get_thread.json`: reference only syncs 3 of 6 real IMAP folders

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

Same root cause explains `Email/query`'s `total` being off by one
(reference 1054 vs candidate 1055 - Sent alone differs, 799 vs 800) and
the reference INBOX's `unreadThreads` (10) diverging sharply from
`unreadEmails` (1), which the candidate doesn't attempt to replicate (see
the `totalThreads`/`unreadThreads` entry below).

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

## `mailbox/query_sorted.json`, `email/query_get_thread.json`, `mutating/mailbox_create_destroy.json`: reference echoes request args in the `Foo/query` response

`jmap-perl`'s `Mailbox/query`/`Email/query` responses include the
request's `filter`, `sort`, and (for Email) `collapseThreads` arguments
verbatim. RFC 8620 §5.5 does not include these in the `Foo/query` response
object (only `accountId`, `queryState`, `canCalculateChanges`, `position`,
`ids`, and optionally `total`/`limit`). Not replicated; a spec-conformant
client must ignore unknown response properties regardless.

## `mailbox/query_sorted.json`, `email/query_get_thread.json`: `canCalculateChanges` is `false`, reference says `true`

Accurate for the candidate's current state: there is no persistent
change-log yet (see `internal/store` and the TODOs in
`internal/jmapmail/mailbox.go` and `state.go`), so `Mailbox/changes` and
`Email/changes` can only serve the `sinceState == current` case and return
`cannotCalculateChanges` otherwise per RFC 8620 §5.2. `canCalculateChanges:
false` reflects that honestly. Revisit once a change log lands.

## `mailbox/get.json`: `totalThreads`/`unreadThreads` are approximated as message counts

RFC 8621 §2 requires exact distinct-thread counts per mailbox. Computing
those correctly needs a References/In-Reply-To index across the whole
account (see `internal/jmapmail/thread.go`'s `threadGraph`); per-Mailbox/get
counts approximate them as the message counts instead (see the TODO in
`mailbox.go`). The reference's own counts (e.g. INBOX `totalThreads: 251`
vs `totalEmails: 253`, `unreadThreads: 10` vs `unreadEmails: 1`) show real
thread collapsing happening server-side; this is a known gap, not a
deliberate non-replication - fixing it means threading Mailbox/get through
the same graph Thread/get uses, at the cost of an account-wide scan on
every Mailbox/get call.

## `email/query_get_thread.json`: `preview` truncation style differs

Both sides truncate to the same length, but the candidate appends "…" to
mark truncation and reference doesn't; separately, for an HTML body with no
visible text (`<div dir="auto"></div>`) the candidate's preview is empty
after stripping tags while the reference preview is a single space. RFC
8621 §4.1.4 leaves preview's exact truncation/whitespace behavior
server-defined. Not worth matching byte-for-byte.

## `email/query_get_thread.json`: `Thread/get` `emailIds` order can differ for a thread member outside the original query window

When a thread's third message wasn't part of the original `Email/query`
result set (found instead via `Thread/get`'s own full-account scan), its
position in the sorted-by-`receivedAt` `emailIds` array occasionally
disagrees with the reference's. Both sides agree on thread *membership*
(the same three messages); only the array position of the
previously-unseen member differs, most likely from sub-second timestamp
precision or a References-chain-based ordering rule on jmap-perl's side
rather than pure `receivedAt` sort. Not chased further given RFC 8621 §3
doesn't mandate tie-breaking behavior.

## Milestone 2: Email ids are not stable across a Mailbox rename

Fixed for Mailbox ids: `internal/store/mailbox_ids.go` persists a stable
id per IMAP mailbox name, minted on first sight and carried forward across
`Mailbox/set` renames (`RenameMailboxID`) - found via this milestone's own
write-path verification script, which renamed a freshly created test
mailbox and discovered `Mailbox/get` could no longer find it by its
original id (a real RFC 8620 §1.2 id-immutability violation, not merely a
known-difference).

Not fixed for Email ids: an Email's id and blobId are still
`encodeEmailID(mailboxName, uid)` (see `internal/jmapmail/email.go`) -
literally embedding the IMAP mailbox name, not the stable mailbox id. A
`Mailbox/set` rename therefore still silently invalidates every Email id
in that mailbox. Fixing this properly means keying Email identity off the
stable mailbox id (or a persistent per-message identity independent of
mailbox+UID entirely, which is what a real Message-ID-indexed local cache -
already flagged as future work throughout this package - would provide).
Documented rather than fixed now: mailbox renames are far less frequent
than email reads/writes, and the fix touches every call site that
threads a mailbox name through IMAP operations (`FetchEnvelopes`,
`AppendMessage`, `CopyMessage`, `ExpungeMessage`, `FetchTextParts`,
`FetchRaw`), not just id encoding.

## Milestone 3: `submission/identity_and_submission_get.json`

`Identity/get` ignores the request's `properties` filter: asking for only
`["email"]` still gets back every field, including a long list of
jmap-perl-proprietary Identity extensions that aren't in RFC 8621 §6.1 at
all (`addBccOnSMTP`, `autoBcc`, `enableExternalSMTP`, `isAutoConfigured`,
`popLinkId`, `saveAttachments`, `saveOnSMTP`, `saveSentTo`, `smtpPassword`,
`smtpPort`, `smtpRemoteService`, `smtpSSL`, `smtpServer`, `smtpUser`,
`useForAutoReply` - these expose the account's own SMTP configuration
through the Identity object, which is jmap-perl-specific). The candidate
only implements the RFC 8621 §6.1 Identity properties and correctly
respects `properties` filtering; not worth widening to match.

`EmailSubmission/get` with `"ids": null` is rejected by the reference with
`invalidArguments` (`"arguments": ["ids"]`) instead of returning every
submission, which is what RFC 8620 §5.1's generic `Foo/get` semantics call
for and what the candidate does. Likely a reference-side gap specific to
this method (plain `Mailbox/get`/`Email/get` with `ids: null` both work
against the reference) rather than a deliberate restriction; not
replicated.

Both directions favor the candidate being closer to the RFC text, which
this repo cares about more than jmap-perl bug-for-bug fidelity - see
README.md's Layer 1 (RFC conformance) vs. Layer 2 (behavioral parity)
distinction.
