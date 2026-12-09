# Manual sources

Every public command gets a section 1 page. Only the root and its immediate
subcommands have handwritten sources in `man1/`; Cobra generates deeper command
pages directly from their Go definitions.

| Command or guide | Edit | Read installed page |
| --- | --- | --- |
| `conductor` | `man1/conductor.md` | `man conductor` |
| `conductor workflow` overview and details | `man1/conductor-workflow.md` | `man conductor-workflow` |
| `conductor workflow start` reference | Cobra definition in `cmd/workflow.go` | `man conductor-workflow-start` |
| Worker guide | `man7/conductor-workers.md` | `man 7 conductor-workers` |

## Editing a command

For the root and top-level commands, the `man1/` file supplies the manual's
description and any additional sections.
Start with common use, then add detailed behavior and uncommon examples. Use
Markdown headings and fenced code blocks. A simple command can have a short page.

Cobra generates the name, synopsis, options, common help examples, and command
cross-references from the Go command definition. Edit flag descriptions and short
`--help` text there. Do not duplicate generated sections in the Markdown file.

For deeper commands, Cobra also supplies the description from `Long` or `Short`.
Keep that help concise. Put longer explanations and uncommon examples under a
heading in the corresponding top-level manual. Do not create Markdown sources
for deeper commands.

Section 7 guides are fully authored, including their titles and headings. Use them
for tutorials and topics spanning commands; they need not match the command tree.

When adding or renaming a top-level command, add or rename its `man1/` source too.
Aliases share their command's page. Hidden commands and Cobra's built-in help
command are excluded. Tests enforce source coverage for the root and top level,
reject extra or empty sources, and check generated pages for every public command.

## Preview and check

From the repository root:

```sh
go run . man --view workflow-start
go run . man --view 7 workers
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
