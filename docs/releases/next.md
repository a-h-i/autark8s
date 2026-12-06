## Fixed

- `autark8s init --tools <release>` pins the tools archive as well as the CLI: it pinned only the CLI, so the scripts and checks were not installed.

## Changed

- The `alert-rules` check accepts any link as an alert's `runbook_url`, such as a wiki page. A link to a file in the project's repository must still name a file that exists.
