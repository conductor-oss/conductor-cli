# Contributing

Run commands from the repository root unless stated otherwise. The CLI usage
reference is in [README.md](README.md). Read [CONTEXT.md](CONTEXT.md) for project
terminology and [the architecture decisions](docs/adr/) before changing the
areas they cover.

## Development tools

The module requires **Go 1.25.0 or newer**, as declared in [go.mod](go.mod).
The main checks need Go, a C compiler for the race detector, a POSIX shell,
Task, and golangci-lint. Git and curl are used for checkout and tool installation.
The commands below cover macOS and Debian/Ubuntu; use a Linux environment such
as WSL2 on Windows to run the same shell and terminal tests.

### Go and system tools

On macOS, install the Xcode Command Line Tools if they are missing, then use
[Homebrew](https://brew.sh/):

```sh
xcode-select --install
brew install go git curl
```

On Debian/Ubuntu:

```sh
sudo apt update
sudo apt install golang-go git curl ca-certificates build-essential bash tar gzip
```

Check the selected Go version **inside this repository**:

```sh
export GOTOOLCHAIN=auto
go version
go env CGO_ENABLED CC
```

Go 1.21 and newer can [download the toolchain required by go.mod automatically](https://go.dev/doc/toolchain).
If your distribution supplies an older Go release, or automatic downloads are
disabled, install Go 1.25.0 or newer using the
[official Go installer](https://go.dev/doc/install). Keep cgo enabled for
`task test` and `task check`; the race detector requires it and a C compiler.

### Task and golangci-lint

Install the same versions as [CI](.github/workflows/ci.yml): **Task 3.54.0** and
**golangci-lint 2.14.0**. These commands download prebuilt binaries and verify
their release checksums; they do not build the tools with the project's Go.
See the upstream [Task](https://taskfile.dev/docs/installation) and
[golangci-lint](https://golangci-lint.run/docs/welcome/install/local/)
installation instructions.

```sh
mkdir -p "$HOME/.local/bin"
curl -fsSL https://raw.githubusercontent.com/go-task/task/v3.54.0/install-task.sh |
  sh -s -- -b "$HOME/.local/bin" v3.54.0
curl -fsSL https://raw.githubusercontent.com/golangci/golangci-lint/v2.14.0/install.sh |
  sh -s -- -b "$HOME/.local/bin" v2.14.0
export PATH="$HOME/.local/bin:$PATH"
task --version
golangci-lint version
```

Add the PATH export to your shell startup file. When updating the tool versions,
update these instructions and CI together. Avoid unpinned `go install ...@latest`:
[Task 3.54.0 requires Go 1.26.4 to build](https://github.com/go-task/task/blob/v3.54.0/go.mod),
and [golangci-lint 2.14.0 requires Go 1.26.0](https://github.com/golangci/golangci-lint/blob/v2.14.0/go.mod).
Their prebuilt binaries can be used with this project's Go 1.25.0 toolchain.
The linter must also support the Go version you use to build the project; see
its [Go compatibility guidance](https://golangci-lint.run/docs/welcome/faq/).

`gofmt` comes with Go. The configured import formatter runs through golangci-lint,
so a separate `goimports` installation is unnecessary. JUnit conversion runs
`go-junit-report` v2.1.0 through `go run` in the Taskfile; no separate binary
installation is needed.

### Tools for specific work

| Work | Additional tools |
| --- | --- |
| npm packaging | Node.js and npm; Go and Task also run during prepack |
| Manual viewing and rendering tests | `man` and `groff` |
| Completion syntax checks | Bash and Zsh; each check runs when its shell is available |
| Server-backed E2E tests | Bats >= 1.8, jq, curl, GNU coreutils, and Java 25+ for the local server |
| Python deploy E2E tests | Python 3 with venv support; the fixture installs its pinned dependencies |

Install the tools for these optional checks on macOS:

```sh
brew install node groff bash zsh bats-core jq coreutils openjdk@25 python
export PATH="$(brew --prefix coreutils)/libexec/gnubin:$PATH"
export PATH="$(brew --prefix openjdk@25)/bin:$PATH"
```

macOS includes `man`. The coreutils PATH entry makes GNU `timeout` available
under the name used by the E2E suites. The Java PATH entry exposes Homebrew's
keg-only JDK to the CLI.

On Debian 13 or Ubuntu 24.04:

```sh
sudo apt install nodejs npm man-db groff zsh bats jq coreutils python3 python3-venv
```

For local server tests on Linux, also install Java 25 or newer using the
[Adoptium installation instructions](https://adoptium.net/installation/linux).
Ensure `java` is available in PATH.

Check the tools relevant to your change:

```sh
node --version
npm --version
groff --version
bats --version
java -version
python3 --version
```

## Build and run

```sh
go mod download
task build
./conductor --help
task check
```

`task build` writes `conductor` in the repository root. `task install` installs
the CLI into `GOBIN`, or the Go workspace's bin directory when GOBIN is unset.
Build metadata can be supplied explicitly:

```sh
task build VERSION=dev COMMIT="$(git rev-parse --short HEAD)"
```

To check against the exact minimum Go version instead of your installed version:

```sh
GOTOOLCHAIN=go1.25.0 task check
```

This downloads Go 1.25.0 into the Go toolchain cache if needed. Unit and CLI
behavior tests use local fixtures and do not require a running Conductor server.

## Code structure

| Location | Responsibility |
| --- | --- |
| `main.go`, `cmd/root.go` | Entry point, Fang execution, shared flags, configuration, and client initialization |
| `cmd/` | Cobra commands, argument validation, terminal interaction, and output formatting; tests sit beside the code |
| `internal/cliconfig/` | Profile paths and configuration-source resolution |
| `internal/transport/` | Shared HTTP transport and authentication for endpoints outside the Conductor Go SDK |
| `internal/agent/` | Agent client, service behavior, and streamed events |
| `internal/taskworker/`, `internal/deploy/` | Worker execution and agent discovery/deployment |
| `internal/progress/`, `internal/testutil/` | Progress rendering and terminal test support |
| `cmd/manual/` | Embedded Markdown manual sources |
| `test/e2e/` | Bats suites and fixtures that exercise the built CLI against servers |
| `Taskfile.yml`, `.golangci.yml`, `.github/workflows/` | Local checks, formatting/lint rules, and CI orchestration |

Follow the existing command constructors and registration patterns in the area
you change. Keep terminal presentation in `cmd/` and reusable behavior in the
relevant internal package. Reuse the existing SDK or shared transport and resolved
configuration rather than adding another authentication or configuration path.
Pass request contexts through to I/O. Keep shell completion and manual generation
free of API calls, credential loading, prompts, and update checks.

Run `task fmt` to apply the configured formatting. Keep check commands in
Taskfile.yml so contributors and CI run the same checks. Put new tests beside
the behavior they exercise and use the existing subprocess and HTTP fixtures.

### Extending JavaScript workers

Custom Go functions exposed to JavaScript belong in `injectUtilities()` in
`internal/taskworker/goja.go`. Add them to the existing Goja runtime and follow
the error-return and context-handling patterns of neighboring utilities.
The CLI command wiring remains in `cmd/worker.go`.

Add utility tests in `internal/taskworker/goja_test.go` and handler tests in
`internal/taskworker/goja_handler_test.go`, then rebuild the CLI:

```sh
go test -race ./internal/taskworker
task build
```

Document the JavaScript interface in [WORKER_JS.md](WORKER_JS.md). A custom build
is required to expose new Go functions; worker scripts alone cannot import Go
libraries. For external programs and dependencies, use the
[stdio worker protocol](WORKER_STDIO.md).

## Testing

Run `task check` for formatting, lint, build, race-enabled tests, and JUnit conversion.

| Command | Result |
| --- | --- |
| `task fmt:check` | Check formatting without editing files |
| `task lint` | Run the configured linters |
| `task test` | Run all Go tests with the race detector, without report files |
| `task test:coverage` | Also write `coverage.out` |
| `task test:json` | Write `test-results.json` |
| `task test:junit` | Convert the existing JSON report to `test-results.xml` |
| `task check COVERAGE=true` | Run all checks and add coverage |

`COVERAGE=true` also works with `task test:json`. Run a focused package or test
while developing, then run the full checks before submitting:

```sh
go test -race ./cmd -run 'TestCompletion|TestDocumentation'
go test -race ./internal/transport
```

Server-backed tests are separate from `task check`; see [End-to-end tests](#end-to-end-tests).

### CLI output and test reports

Fang controls CLI help and error text, including capitalization: tests expect
`USAGE`, `COMMANDS`, and `Unknown flag:`, not Cobra's default strings. Exercise
the production `Execute` path through the subprocess helpers in
`cmd/behavior_test.go`; calling Cobra directly bypasses this formatting. The
helpers isolate global state and set `NO_COLOR=1`, so redirected output must not
contain terminal controls. PTY tests in `cmd/terminal_test.go` check rendered
terminal output on Linux and macOS.
Preserve `GOCOVERDIR` in subprocess environments: coverage-instrumented binaries
otherwise emit warnings on stderr and fail output assertions.

Keep full test/subtest names well below 1 KiB, including parent names. Use short
`t.Run` case labels; put long descriptions and payloads in comments or assertion
messages. [Go splits JSON output into 1 KiB chunks](https://github.com/golang/go/blob/go1.25.0/src/cmd/internal/test2json/test2json.go#L76-L97),
and [go-junit-report's JSON reader](https://github.com/jstemmer/go-junit-report/blob/v2.1.0/parser/gotest/internal/reader/reader.go#L103-L125)
parses each chunk as a complete line. Long names can therefore produce truncated
JUnit cases with `No test result found` even when Go tests pass and conversion
exits successfully. Check the generated XML for errors when changing test names.

## End-to-end tests

Bats suites that drive the built `conductor` binary against a real Conductor
server. See [ADR-0001](docs/adr/0001-e2e-tests-are-tag-selected-bats-suites.md)
for why bats and why tags; see [CONTEXT.md](CONTEXT.md) for the meaning of
*tier*, *venue* and *local server suite*.

Build the CLI with `task build`; the suites invoke `./conductor`. Install the
E2E tools listed under [Tools for specific work](#tools-for-specific-work).
Run suites from the **repository root**. E2E tests are separate from `task check`.

### Running

Against a local Conductor server:

```bash
conductor_binary="$PWD/conductor"
server_workdir=$(mktemp -d)
(cd "$server_workdir" && "$conductor_binary" server start --version 3.32.0)
export CONDUCTOR_SERVER_URL=http://localhost:8080/api
export CONDUCTOR_SERVER_TYPE=OSS
bats --filter-tags 'tier:pr,!orkes-only' test/e2e/
./conductor server stop
```

The server writes its SQLite database in its working directory. Keep the scratch
directory for debugging, or remove it after stopping the server; do not run the
server from the repository root. Use a separate directory for each Server Version.

This is what CI does, and starting the server through the CLI rather than with
`java -jar` is what gives `server.bats` a CLI-managed Local server to assert against.

To reproduce the CI leg, pass its Server Version — the checks list names the version in
the job title. CI pins one, the current release, declared in a single place: the
`server-versions` job in [`e2e.yml`](.github/workflows/e2e.yml).

See [Changing which Server Versions CI tests](#changing-which-server-versions-ci-tests)
for download checks and [ADR-0006](docs/adr/0006-e2e-pins-a-published-server-version.md)
for the reasons behind the current pins.

Against a remote Conductor server:

```bash
export CONDUCTOR_SERVER_URL=https://your-server/api
export CONDUCTOR_AUTH_KEY=... CONDUCTOR_AUTH_SECRET=...
export CONDUCTOR_SERVER_TYPE=Enterprise
bats --filter-tags 'tier:pr,!oss-only,!unauthenticated' test/e2e/
# Run the unauthenticated tag separately with credentials unset.
```

Nightly tier (spends model tokens, installs `agentspan` from PyPI):

```bash
bats --filter-tags 'tier:nightly' test/e2e/
```

> In CI the nightly tier is **manual-only**: there is no cron trigger, so it runs
> only via *Run workflow* on the Actions tab with `run_nightly` checked. The tag is
> named for its intended cadence, not its current wiring. Enabling the schedule means
> uncommenting the `schedule:` block in `.github/workflows/e2e.yml` and dropping the
> `workflow_dispatch` condition on the `e2e-nightly` job.

A single suite, or a count without running anything:

```bash
bats test/e2e/agent.bats
bats --count --filter-tags 'tier:pr,!orkes-only' test/e2e/
```

#### What the local server run should report

Use `bats --count --filter-tags 'tier:pr,!orkes-only' test/e2e/` to inspect the
selected test count. Check skips against their issue references and prerequisites;
for example, `needs:timeout` requires GNU `timeout` on macOS.

Anything skipping with *"no CLI-managed local server is running"* means the server was
not started through `conductor server start`, so the six `server.bats` tests did not
run. CI fails the leg on that rather than letting the coverage vanish quietly:

```bash
bats --filter-tags 'tier:pr,!orkes-only' test/e2e/ | grep '# skip'
```

### Changing which Server Versions CI tests

The local server suite runs once per pinned Server Version. All the pins live in one place —
the `server-versions` job in [`e2e.yml`](.github/workflows/e2e.yml):

```json
[
  { "version": "3.32.0", "blocking": true  }
]
```

`blocking: true` means that leg can fail a merge. Exactly one entry must be blocking, and
the job refuses to start otherwise. Any further entry must therefore be
`"blocking": false`: it runs on the same pull requests and reports in the same checks
list under a job name marked *non-blocking*, but cannot gate a merge, so version skew
that predates your change can't block it.

Only the current release is pinned today. Older lines were tried and dropped —
[ADR-0006](docs/adr/0006-e2e-pins-a-published-server-version.md) explains why, and
what would make pinning one worthwhile again.

#### Before adding a version, check it exists

The jar bucket carries only a *subset* of the server repo's tags — some tagged versions
are simply absent. Check with a `HEAD` first:

```bash
server_version=3.32.0
curl -sI "https://conductor-server.s3.us-east-2.amazonaws.com/conductor-server-$server_version.jar" | head -1
```

`200` means the artifact is available. `403` means it cannot be downloaded,
even if a matching Git tag exists in the server repository.

CI checks this too, and treats the two cases differently: an unavailable **blocking** pin
fails the preflight outright, while an unavailable **non-blocking** pin only drops its own
leg, with a warning saying so. Failing the whole preflight would skip the blocking leg as
well, which would let an older version gate a merge through the back door.

#### The four changes you're likely to make

| Goal | Change |
|---|---|
| Bump the blocking pin for a new release | Edit the `version` of the `blocking: true` entry |
| Add a line to the matrix | Add an entry with `"blocking": false` |
| Stop testing a line | Delete its entry |
| Make an older line gate merges | Flip its `blocking` to `true` and the old one to `false` |

Nothing else needs touching: the job name, the jar cache key, and the nightly job's
version all derive from these entries. Adding a leg costs one jar download the first
time and is cache-hit afterwards, because pins are immutable.

Promoting an older line to blocking is a one-line edit but a real commitment — it means
the suite must pass against that line, and today the older lines fail tests for reasons
that are server-side, not CLI-side. Expect to fix or tag around those first.

Before changing the matrix, run the [local-server checks](#running) with the
proposed version and a fresh database. Use `bats --count` with the same tags to
inspect the selected tests.

### Tags

| Tag | Meaning |
|-----|---------|
| `tier:pr` | Runs on every pull request. Free and deterministic. |
| `tier:nightly` | Costs money, or depends on a third party, or is non-deterministic. Intended for a nightly cadence; currently run manually only. |
| `orkes-only` | Runs against the remote server with the required APIs and connection settings. |
| `oss-only` | Requires the CLI-managed local server. |
| `unauthenticated` | Needs a *secured* server reached *without* credentials. Must be excluded from authenticated runs. |
| `needs:llm` | Requires a model provider credential. |
| `needs:agentspan` | Requires the `agentspan` Python package. |
| `needs:timeout` | Requires GNU `timeout(1)` (absent on stock macOS). |

Selection uses **negation**, so untagged tests run everywhere. Tag only the
exceptions. `bats` `file_tags` can be added to by `test_tags` but never subtracted,
which is why the default has to be permissive.

### Conventions

- One suite per command, named `<command>.bats`.
- Numbered test names (`"1. Create workflow definition"`), so ordering is legible in
  output.
- `setup_file` checks for `./conductor` and cleans up leftovers from prior runs;
  `teardown_file` cleans up again. Tests must be re-runnable without manual reset.
- Assert on `$status` as well as `$output`. The CLI exits non-zero on failure, so
  status assertions are meaningful.
- `echo "Output: $output"` before assertions, so failures are diagnosable from CI
  logs.
- Suites are self-contained: helpers are duplicated per file rather than shared, in
  keeping with the existing suites.

#### Tests for known defects

Assert the **correct** behaviour, then `skip` with the issue number:

```bash
@test "12. Agent compile returns an execution plan" {
    skip "known broken: #96 — CLI sends a bare config, server rejects it"
    ...
}
```

CI stays green, the gap is executable documentation, and verifying a fix is just
removing the line. A skip that outlives its defect is a lie — delete it as part of
the fix.

#### Mixed-tier suites

Put the tier in `test_tags` per test rather than in `file_tags`, since `file_tags`
applies to every test in the file and cannot be overridden. `agent.bats` does this.

### Fixtures

`test/e2e/fixtures/python_agents/` is a minimal project used by `deploy.bats` to exercise
agent discovery. `deploy.bats` provisions its `.venv` on first run from the pinned
[requirements.txt](test/e2e/fixtures/python_agents/requirements.txt), and skips
when those dependencies cannot be provisioned.

`conductor deploy` shells out to `python -m agentspan.cli.discover`, so the
`agentspan` package must be importable. The suite creates a `.venv` in the fixture directory on first
run; `conductor deploy` auto-detects `<project>/.venv/bin/python`.

Setup performed by the suite (or run manually):

```bash
(
  cd test/e2e/fixtures/python_agents
  python3 -m venv .venv
  ./.venv/bin/pip install -r requirements.txt
)
```

Note `--path` discovery skips `__init__.py`, so the agents live in `agents.py`.

## CLI documentation and manuals

Every public command gets a section 1 page. Only the root and its immediate
subcommands have handwritten sources in `cmd/manual/man1/`; Cobra generates deeper
command pages directly from their Go definitions.

Fang registers a hidden `man` command by default to generate a section 1 page
from command metadata. This CLI uses `manCommand()` in `cmd/man.go` to combine
Cobra's generated command reference with the longer descriptions and examples
in `cmd/manual/man1/`. Generated section 1 pages go in `man/man1/`.

Keep `fang.WithoutManpage()` in the `fang.Execute` call in `cmd/root.go`.
It disables Fang's built-in command while keeping the CLI's manual generation,
installation, and `--view` support. Without it, two commands named `man` are
registered, and dispatch depends on command ordering. `TestManCommandRegistration`
checks that only one `man` command exists after the production `Execute` path.

| Command or guide | Edit | Read installed page |
| --- | --- | --- |
| `conductor` | `cmd/manual/man1/conductor.md` | `man conductor` |
| `conductor workflow` overview and details | `cmd/manual/man1/conductor-workflow.md` | `man conductor-workflow` |
| `conductor workflow start` reference | Cobra definition in `cmd/workflow.go` | `man conductor-workflow-start` |
| Worker guide | `cmd/manual/man7/conductor-workers.md` | `man 7 conductor-workers` |

### Editing a command

For the root and top-level commands, the `man1/` file supplies the manual's
description and any additional sections.
Start with common use, then add detailed behavior and uncommon examples. Use
Markdown headings and fenced code blocks. A simple command can have a short page.

Cobra generates the name, synopsis, options, common help examples, and command
cross-references from the Go command definition. Edit flag descriptions and short
`--help` text there. Do not duplicate generated sections in the Markdown file.

For deeper commands, Cobra also supplies the description from `Long` or `Short`.
Put longer explanations and uncommon examples under a heading in the corresponding
top-level manual. Do not create Markdown sources for deeper commands. For all
commands, keep `Long` within 60 words and `Example` within 40 words.

Section 7 guides are fully authored, including their titles and headings. Use them
for tutorials and topics spanning commands; they need not match the command tree.

When adding or renaming a top-level command, add or rename its `man1/` source too.
Aliases share their command's page. Hidden commands and Cobra's built-in help
command are excluded. Tests enforce source coverage for the root and top level,
reject extra or empty sources, and check generated pages for every public command.

### Preview and check

From the repository root:

```sh
go run . man --view workflow-start
go run . man --view 7 workers
task man:generate
go test ./cmd -run 'TestMan|TestCommandLongWordLimit'
```

Generated roff pages are build output; edit these sources instead. Installation
preserves the same `man1/` and `man7/` layout, with `.1` and `.7` extensions.

`task man:generate` regenerates `man/` from the current source using Go.
`npm pack` and `npm publish` run the prepack script, which removes old generated
pages, calls this task, and refreshes the `man` list in `package.json`. Packaging
requires Task and Go. The generated directory is ignored by Git and included in
the npm tarball; installation from that tarball requires neither Task nor Go.
The npm installer downloads
the release matching the package version so the binary and manuals stay together.

For npm packaging changes or changes to the command tree, refresh the generated
manual list and inspect the package contents:

```sh
npm run prepack
npm pack --dry-run
```

Review the tracked `package.json` manifest change with the command change.
