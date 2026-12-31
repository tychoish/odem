# Validation evidence

2026-12-31. Changes are uncommitted and unpublished. Each row below is one
complete invocation, not a combination of partial runs. Exact common command:
`./scripts/validate` (initializes a fresh fixture, `go build ./...`,
`go vet ./...`, `go test -race -p 1 ./...`, and removes the fixture on exit).
All runs use installed Go 1.27.5-X:nodwarf5. Each checkout uses its own go.mod.

| Checkout | Starting head | Complete gate | Log |
| --- | --- | --- | --- |
| main | 57bba39 | PASS (exit 0); db 366.013s, tgbot 325.577s; fixture cleanup verified | /tmp/odem-main-validation.log |
| secretary (.wt/pr-2) | 105489a | PASS (exit 0); fixture cleanup verified | /tmp/odem-secretary-validation.log |
| miniapp (.wt/pr-3), before final lifecycle edit | e06239a + markdown edits | PASS (exit 0); superseded by final invocation below | /tmp/odem-miniapp-validation.log |
| miniapp (.wt/pr-3), final code | e06239a + local changes | PASS (exit 0); fixture cleanup verified | /tmp/odem-miniapp-final-validation.log |
| fresh .wt/validation-a | 57bba39 + validation script | PASS (exit 0); fixture cleanup verified | /tmp/odem-fresh-a-validation.log |
| fresh .wt/validation-b | 57bba39 + validation script | PASS (exit 0); fixture cleanup verified | /tmp/odem-fresh-b-validation.log |

The fresh worktrees were created from main and initialized with
`git -c protocol.file.allow=always submodule update --init --recursive --reference /home/tychoish/src/odem/pkg/db/fasoladb`.
Both run the same validation script concurrently with distinct TMPDIR paths.
Within each invocation packages run serially because they share that invocation's
fixture. No assertion of package-process isolation within one invocation is made.
Main's ranking/database suite passed within Go's default ten-minute package
timeout under concurrent load.

Additional checks:

- `golangci-lint run`: PASS, 0 issues on main, secretary, and final miniapp code.
- Miniapp: `go test ./pkg/miniapp/...`: PASS.
- `go test -race ./cmd/ep ./pkg/miniapp ./pkg/tgbot -run 'TestTelegramServicesLifecycle|TestCustomLayout|TestPageOverride|TestAppsCommandDispatchAndMenuButton'`: PASS (targeted run).
- Final peer-error regression: `go test -race ./cmd/ep -run TestTelegramServices`: PASS.
- `go test ./pkg/miniapp -run '^$' -bench Renderer -benchmem`: PASS, default,
  custom, and conflicting definitions at 10/100/500 pages. Log:
  /tmp/odem-renderer-bench.log. At 500 pages allocations are 8.73/5.88/6.03 MB;
  growth is approximately linear in page count with fixed shared definitions.
- Secretary: `go test ./pkg/secretary/... && go build ./...`: PASS.
- Secretary minimum toolchain: `GOSUMDB=sum.golang.org GOTOOLCHAIN=go1.27.0 go test ./pkg/secretary/...`
  and `GOSUMDB=sum.golang.org GOTOOLCHAIN=go1.27.0 go build ./...`: PASS.
- `git diff --check`: PASS on all three implementation checkouts.

Preflight failures and retries:

- Initial sandbox runs could not write Go caches. Gates were rerun with cache
  and localhost access; no failed attempt is counted as a passing full run.
- Secretary's submodule directory initially contained copied database files
  without initialized Git metadata. Preflight rejected it. Files were preserved
  at /tmp/odem-secretary-fasoladb-preflight-backup before initializing the real
  pinned submodule and rerunning the gate.
- Minimum-toolchain download initially failed with GOSUMDB=off; enabling official
  checksum verification allowed the Go 1.27.0 tests and build to pass.
- Org tracker lint reports existing document-wide findings; unrelated headings
  were left untouched. Read-only denote verification passed.

## PR #3 generic framework extraction follow-up

Initial verified changes committed as main ba7f057, secretary ea68e80,
and miniapp 12976b4. A separate refactoring commit extracts generic Config,
launch tools and shared assets into pkg/miniapp and moves the application into
sibling pkg/viewer. Prior evidence above is a historical snapshot.

- `go list -deps ./pkg/miniapp`: the sole Odem package is pkg/miniapp itself.
- Focused framework/server/launch/lifecycle race tests: PASS.
- `golangci-lint run`: PASS, 0 issues (/tmp/odem-pr3-extraction-lint.log).
- `go run ./cmd/odem.go miniapp --help`: PASS.
- Independent compiled consumer: `go run /tmp/odem-miniapp-smoke.go`: PASS;
  health, full page, contextual escaping, static JS and HTMX fragment over HTTP.
  Log: /tmp/odem-pr3-extraction-smoke.log.
- Full `./scripts/validate` after the final source edit: PASS (exit 0), including
  build, vet, and the entire race suite; fixture cleanup verified;
  /tmp/odem-pr3-extraction-validation.log.

Refactoring review: removed application configuration imports from the framework,
moved reusable launch helper implementations and their tests together, retained
app registry/config mapping in application code, and kept domain parsing with
the viewer. No pass-through compatibility aliases or duplicate implementations.
Process review: dependency inspection and an independent consumer smoke check
verify the package boundary in addition to the ordinary full validation gate.
