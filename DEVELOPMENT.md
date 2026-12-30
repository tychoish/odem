# Development and review

Initialize submodules with `git submodule update --init --recursive` before
building. Check the Go version in `go.mod`, the module cache, and any network
or localhost socket restrictions before starting parallel validation.

Use a separate temporary directory for each checkout or concurrent test run.
The minutes database is stored in `TMPDIR`, or the system temporary directory
when `TMPDIR` is unset. Initialize it before tests and keep package execution
serial because packages in one run share the fixture:

```sh
export TMPDIR="$(mktemp -d)"
go run ./cmd/odem.go setup
go build ./...
go test -race -p 1 ./...
```

Remove the temporary directory when the run finishes. Running tests that bind
localhost may require permission in restricted environments. CI additionally
runs golangci-lint; run the same lint check locally when available. Record the
exact commands, branch commit, failures, and any separate retries in the
handoff. Do not describe separate partial runs as a single full passing run.

For review feedback, track each thread and review-body comment against the
requested outcome, affected code, validation, and resulting commit. Inspect the
full scope, including compatibility and edge cases, before marking a thread
resolved. Leave partial fixes open and identify the remaining work. Prefer
existing project and standard-library facilities over pass-through wrappers,
duplicate types, unnecessary compatibility layers, and repeated string
operations; inspect sibling code before adding a shared abstraction.
