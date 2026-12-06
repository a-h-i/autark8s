# Contributing

## Branches

`main` is the only long-lived branch. Work happens on a short-lived branch named after the change:

```text
<type>/<summary>
```

- **The type** is one of the commit types below.
- **The summary** is a few lowercase words joined by `-`.
- **`renovate/`** is Renovate's prefix: don't use it for your own branches.

For example:

```text
docs/cli-reference
```

## Commits and pull requests

Commit messages and pull request titles follow [Conventional Commits](https://www.conventionalcommits.org/):

```text
<type>(<scope>): <summary>
```

- **The scope is optional.**
- **Types:** `feat`, `fix`, `docs`, `test`, `refactor`, `ci`, `build`, `chore`.
- **A breaking change** has `!` before the colon and a `BREAKING CHANGE:` footer.

For example:

```text
docs(cli): give every command an example
```

## Guides

| Guide                                                                                        | For                                                                |
| -------------------------------------------------------------------------------------------- | ------------------------------------------------------------------ |
| [docs/contributing/layout.md](docs/contributing/layout.md)                                   | Where a file goes                                                  |
| [docs/contributing/testing.md](docs/contributing/testing.md)                                 | What is tested, where and when                                     |
| [docs/contributing/test-writing-guide.md](docs/contributing/test-writing-guide.md)           | Writing a test or a check                                          |
| [docs/contributing/documentation-guide.md](docs/contributing/documentation-guide.md)         | Where a documentation page goes, and which pages the website shows |
| [docs/contributing/runbook-writing-guide.md](docs/contributing/runbook-writing-guide.md)     | Writing a runbook, a procedure or a troubleshooting page           |
| [docs/contributing/dashboard-writing-guide.md](docs/contributing/dashboard-writing-guide.md) | Writing a dashboard                                                |
| [docs/contributing/release-flow.md](docs/contributing/release-flow.md)                       | How a tag becomes a release                                        |
| [docs/contributing/cut-a-release.md](docs/contributing/cut-a-release.md)                     | Cutting a release, step by step                                    |
