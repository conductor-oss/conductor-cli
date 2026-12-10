Install manuals or read them without installing.

# VIEW A PAGE

Use --view with an optional section number and a page name:

```
conductor man --view workflow
conductor man --view workflow-start
conductor man --view workers
conductor man --view 7 server
```

Names may include or omit the conductor- prefix. Section 1 is searched before
section 7 when no section is specified. For example, server selects the command
reference; 7 server selects the local server guide. Tab completion suggests page
names and filters them by section.

Preview requires the system man reader. It formats temporary pages and uses its
normal pager settings, including MANPAGER and PAGER. Temporary pages are removed
when the reader exits. Redirect stdout to save the reader's output.

# INSTALL PAGES

Without --view, install manuals under share/man in the installation prefix on
Linux and macOS. For example, /usr/local/bin/conductor installs manuals under
/usr/local/share/man. The conductor entry on PATH must refer to the running
binary or its npm launcher. A symlink on PATH determines the prefix, rather than
the binary's physical location. If the prefix cannot be determined, specify
--output DIRECTORY.

Use --output to choose a directory regardless of how Conductor was installed.
Installation creates man1 and man7 and replaces matching pages. It does not save
the chosen directory as a new default. If the destination cannot be written, the
command reports an error and suggests --output; it does not select another
directory. Repeat manual installation after upgrading.

The npm package includes generated manuals. npm versions that register manuals
install links automatically. When all manual links already point to this package,
conductor man reports that npm manages the manuals. Otherwise, it installs copies
under the prefix's share/man directory. This supports npm 12, which does not
register manuals automatically. --output always writes a separate export, even
when npm manages the installed manuals.

--view and --output cannot be combined. After a default installation, the command
uses manpath, when available, to check whether the directory is searchable. If
your man reader cannot find installed pages, add the installation directory to
MANPATH. For example, in a POSIX shell:

```
export MANPATH="/custom/prefix/share/man:${MANPATH:-}"
```

When MANPATH is unset, the trailing empty entry preserves the system's default
search path.
