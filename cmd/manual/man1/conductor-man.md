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

Without --view, install manuals under $XDG_DATA_HOME/man, or ~/.local/share/man
when unset. Use --output to choose another directory. Installation creates man1
and man7 and replaces matching pages. Repeat after upgrading.

--view and --output cannot be combined. If your man reader cannot find installed
pages, add the installation directory to MANPATH.
