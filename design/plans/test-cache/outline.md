# Outline

Status: approved 2026-12-23

## What is wanted

A pull request runs only the script tests (bats) its change can affect. The others report the pass they already have.

## Why

- `check` takes 15 to 18 minutes of a pull request, also when it changes only a page. The script tests are the longest part ([findings.md](findings.md)).
- `scripts/pre-push` runs the same tests before each push, all of them or none.

## How we will know

- **Speed:** `check` on a pull request that changes only pages takes under 6 minutes, from 15 to 18. Read from the first ten such pull requests after iteration 2.
- **Trust:** the nightly run, which uses no cached result, finds no failure that a cached pass had hidden. Looked at two weeks after iteration 2.
- **Cover:** every test that runs today still runs when what it reads changes.

## Limits

- The script tests only. The static checks, the Go tests and the Python tests keep their tasks.
- No test is removed, weakened or skipped to gain time.
- A run with an empty cache is not plainly slower than today's, as the pull request's own CI runs show.
- No service of our own to store results.
