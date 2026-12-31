# Repository agent instructions

## Go validation and working notes

Never commit shell code. Run local build, test, lint, and fixture setup as
named tasks through the builder MCP service (`builder__run_task`), using an
explicit checkout directory and unique compilation buffers. Discover available
tasks first; use direct Go commands when a project-specific candidate is absent.

Before full validation, check initialized submodules and the declared toolchain.
Create a unique temporary fixture directory for the invocation, initialize it
with `go run ./cmd/odem.go setup`, and use that same TMPDIR for the subsequent
build, vet, and `go test -race -p 1 ./...` tasks. Remove the directory after all
tasks finish. Packages within one run remain serial because they share a fixture.
CI invokes the same Go commands directly and uses the runner's temporary directory.

Working notes, validation logs, evidence ledgers, and implementation plans belong
in `.agent/`, `.agents/`, or Org tracking files such as `agentic.org`. Keep them
out of the repository root and product documentation. Record each task's exact
command, checkout/head, result and compilation buffer in the active tracker.
