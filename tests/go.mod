module github.com/a-h-i/autark8s/tests

go 1.27.0

// The CLI builds this fixture through a source overlay.
ignore ./scripts/fixtures/ingest-update/update

require golang.org/x/sys v0.51.0
