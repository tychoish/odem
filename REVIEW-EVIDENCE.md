# PR review evidence ledger

Snapshot: 2026-12-31. GitHub resolution state is recorded separately from local verification. No threads were changed by this dry run. Local edits remain uncommitted; recheck the head and rerun applicable gates before publishing or resolving.

## PR #2

Remote head: 105489a69dc86069a817ddf2118e813fe61e8c86. Local checkout: .wt/pr-2.

| Feedback | Requested outcome | Affected code | Verification | Unresolved scope |
| --- | --- | --- | --- | --- |
| [PRRT_kwDORuj8os7JKfWa](https://github.com/tychoish/odem/pull/2#discussion_r5062321597) (resolved remotely) | this is redundant, and likely useless | pkg/db/fs.go | Helper removed; inspected current source | Full branch gate recorded below |
| [PRRT_kwDORuj8os7JKfmh](https://github.com/tychoish/odem/pull/2#discussion_r5062323344) (resolved remotely) | don't need to maintain compatibility, update references and drop  | cmd/ep/secretary.go | Aliases removed; references updated; build passed | None |
| [PRRT_kwDORuj8os7JKf8-](https://github.com/tychoish/odem/pull/2#discussion_r5062325698) (resolved remotely) | nit confirm the leading space is needed | pkg/db/lookup.go | Builder inserts clause separators; query/build inspected | None |
| [PRRT_kwDORuj8os7JKhdm](https://github.com/tychoish/odem/pull/2#discussion_r5062336078) (resolved remotely) | add: "regular" and "practice"  | pkg/secretary/model/model.go | ClassRegular and ClassPractice present; secretary tests passed | None |
| [PRRT_kwDORuj8os7JKiBI](https://github.com/tychoish/odem/pull/2#discussion_r5062339775) (resolved remotely) | should be a method, though likely parsing/scanning a string is likely the wrong interface | pkg/secretary/sqlite/append.go | Typed DecodeEvent and dbx.Query used; secretary tests passed | None |
| [PRRT_kwDORuj8os7JKigU](https://github.com/tychoish/odem/pull/2#discussion_r5062343195) (resolved remotely) | duplicating types is confusing and doesn't really provide value | pkg/secretary/sqlite/models.go | Duplicate file removed; secretary build passed | None |
| [PRRT_kwDORuj8os7JKiqz](https://github.com/tychoish/odem/pull/2#discussion_r5062344268) (resolved remotely) | don't wrap functions as pass through | pkg/secretary/sqlite/models.go | Duplicate file removed; secretary build passed | None |
| [PRRT_kwDORuj8os7JKjI8](https://github.com/tychoish/odem/pull/2#discussion_r5062347491) (resolved remotely) | probably this should be named db | pkg/secretary/sqlite/db.go | Typed singingRow queries and shared timestamp parser; whole-second/null/legacy tests passed; Go 1.27.0 build passed | Retain sqlite: storage-specific package name matches its import path; renaming adds caller churn without behavioral benefit |
| [PRRT_kwDORuj8os7JKjf9](https://github.com/tychoish/odem/pull/2#discussion_r5062349885) (resolved remotely) | use the new stdlib UUID package, also NEVER do raw string concatenation.  | pkg/secretary/sqlite/db.go | Typed singingRow queries and shared timestamp parser; whole-second/null/legacy tests passed; Go 1.27.0 build passed | None |
| [PRRT_kwDORuj8os7JKj6q](https://github.com/tychoish/odem/pull/2#discussion_r5062352852) (resolved remotely) | nit: we don't need the nano precision under any circumstances, can we do something to avoid ever producing it?  | pkg/secretary/sqlite/db.go | Typed singingRow queries and shared timestamp parser; whole-second/null/legacy tests passed; Go 1.27.0 build passed | None |
| Review body PRR_kwDORuj8os8AAAABhGpZ7A | (empty) | n/a | No additional requests | None |

## PR #3

Remote head: e06239a5ff7e5828a4968e909c3a06091ed8860a. Local checkout: .wt/pr-3.

| Feedback | Requested outcome | Affected code | Verification | Unresolved scope |
| --- | --- | --- | --- | --- |
| [PRRT_kwDORuj8os7KknlB](https://github.com/tychoish/odem/pull/3#discussion_r5101504867) (resolved remotely) | avoid raw string concatenation in all cases.  | pkg/tgbot/miniapp_test.go | Uses fmt.Sprintf and capture channel; targeted race test passed | None |
| [PRRT_kwDORuj8os7Kkn68](https://github.com/tychoish/odem/pull/3#discussion_r5101506939) (resolved remotely) | (avoid needing a lock, avoid needing this copy pattern. (it doesn't seem needed at all.) but if you are going to use a lock unlock in a defer.  | pkg/tgbot/miniapp_test.go | Uses fmt.Sprintf and capture channel; targeted race test passed | None |
| [PRRT_kwDORuj8os7KkqkO](https://github.com/tychoish/odem/pull/3#discussion_r5101524593) (open remotely) | this ends up making things n-squared, can you fix?  | pkg/miniapp/render.go | Semantic tests and 10/100/500-page benchmark passed in all three modes | Remote thread remains open; reverify published head before resolution |
| [PRRT_kwDORuj8os7KkthR](https://github.com/tychoish/odem/pull/3#discussion_r5101544586) (resolved remotely) | should not be handling strings like this in production code. use a strings/replacer/buffer (or strut package? | pkg/miniapp/viewer/content.go | Mutable buffer restores ordered semantics; viewer tests passed | Local changes are unpublished |
| [PRRT_kwDORuj8os7Kkvxk](https://github.com/tychoish/odem/pull/3#discussion_r5101560347) (resolved remotely) | shouldn't this use the same service that the rest of the telegram bot uses, seems overly complex to have a separate command just for the miniapp, but may make sense to retain for local-only testing? | cmd/ep/miniapp.go | Shared server worker used; separate command retained for local development | None |
| Review body PRR_kwDORuj8os8AAAABh0aSVg | I think it might make sense to separate miniapp framework code from the actual implementation (different packages.) | pkg/miniapp and pkg/viewer | Follow-up extraction: independent framework Config and launch tools; sibling viewer application | Extraction verified locally by full race gate, lint and standalone HTTP consumer; unpublished |



Independent inspection and verification, 2026-12-31:

- PR #2: removed redundant helper and compatibility aliases; lookup uses dbx.Builder
  to delimit SQL clauses; regular/practice classifications are present; event
  payloads decode through model.DecodeEvent; duplicate models and pass-throughs
  are removed. Package sqlite retains the storage-specific name intentionally.
  IDs use standard library uuid and fmt.Sprintf. Singing and event reads use
  dbx.Query with one domain timestamp parser; database text fields require that
  parser to accept legacy fractions. Timestamp round-trip tests include whole
  seconds, legacy fractions, and nullable finalized_at. `go test
  ./pkg/secretary/...` and `go build ./...` passed using both installed Go 1.27.5
  and exactly Go 1.27.0 (GOSUMDB=sum.golang.org GOTOOLCHAIN=go1.27.0).
- PR #3: Telegram tests use fmt.Sprintf, a capture channel, and no copy/lock.
  Framework and viewer are separate packages. Telegram starts the same miniapp
  worker; the standalone command supports local development. Renderer shared
  templates contain layout and non-page partials only: setup is O(P*S + page
  source size) for P pages and S shared definitions, rather than accumulating
  all page definitions in every clone. Default/custom benchmarks from 10 to
  500 pages show linear allocation growth for fixed S; conflicting definitions
  are now included. Custom pipelines, attribute escaping, page-local overrides,
  concurrent renders, and HTMX are covered by existing semantic tests.
- Local markdown edits restore sequential semantics in a single mutable buffer;
  whitespace/overlap tests were corrected from one-pass artifacts. Literal
  snake_case is preserved. No new scanner or formatting library is warranted.
- Lifecycle inspection found that errgroup's first-error behavior and broad
  cancellation filtering could hide a peer shutdown error. Local edits use the
  existing thread-safe erc.Collector and preserve joined cancellation/failure
  errors. A regression checks both errors through errors.Is.

The rows above are an inventory of remote requests, not authorization to resolve
threads. Renderer remains open remotely. Final gate results are recorded in
VALIDATION.md; refresh both documents for a changed head before resolving.

User-required extraction follow-up (supersedes prior deferral): framework and
Telegram launch helpers are in pkg/miniapp with its own Config; it imports no
other Odem packages. Application handlers/templates/queries moved to pkg/viewer.
Configuration mapping and registration remain in cmd/ep, built-in bot app menu
in pkg/tgbot. Generic assets use Mini App/title and window.Miniapp branding.
No compatibility aliases retain the prior nesting or coupling. Package boundary
inspection, focused regressions, CLI smoke, lint and full gate all passed
before the separate extraction commit. See VALIDATION.md for results.
