# Development and review

Initialize submodules with `git submodule update --init --recursive` before
building. Check the Go version in `go.mod`, the module cache, and any network
or localhost socket restrictions before starting parallel validation.

Run `./scripts/validate` from each checkout. CI uses this same command.
It checks initialized submodules and the dependency cache, creates a fresh
writable temporary directory, initializes the embedded SQLite fixture, builds,
vets, and runs `go test -race -p 1 ./...`. The directory is removed on exit.
Concurrent invocations have separate fixtures; packages within each invocation
remain serial because they share that invocation's fixture. This deliberately
avoids caching a database whose schema or embedded input may have changed.

Preflight requires the Go version declared by that checkout's `go.mod`, writable
Go build/module caches, dependency download access on a cold cache, and permission
to bind localhost sockets. Check these before parallel execution. For restricted
sandboxes, obtain permission for cache writes and socket tests. Run
`golangci-lint run` as the additional CI lint gate. Record the exact command,
branch head, elapsed time, exit status, and log location for each run; label
separate partial retries explicitly.

For review feedback, track each thread and review-body comment against the
requested outcome, affected code, validation, and resulting commit. Inspect the
full scope, including compatibility and edge cases, before marking a thread
resolved. Leave partial fixes open and identify the remaining work. Prefer
existing project and standard-library facilities over pass-through wrappers,
duplicate types, unnecessary compatibility layers, and repeated string
operations; inspect sibling code before adding a shared abstraction.

Maintain `REVIEW-EVIDENCE.md` with one row for every inline thread and nonempty
review body. Record the exact head, requested behavior, affected code, commands
and results, and any missing scope. Before resolving, inspect behavior and
compatibility independently of the implementation summary, rerun the relevant
checks at that head, and confirm the entire request is covered. Never infer
completion from an outdated diff or an existing resolved flag. Keep partial
fixes open. Refresh the ledger whenever the head changes.

Secretary requires Go 1.27+ for standard library uuid. See https://go.dev/doc/go1.27 and https://go.dev/dl/. CI uses go-version-file: go.mod. Writers use whole seconds; readers preserve legacy fractions and nullable finalized_at.
