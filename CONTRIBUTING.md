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
