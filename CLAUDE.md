# remarkable-client

Lets the user talk with Claude Code by drawing on a reMarkable 1 e-ink tablet, and lets Claude
answer on it. A Python MCP server on the Mac (run with `uv`) controls a small Go drawing app on the
tablet over SSH.

## Commands

- Menu: `make`
- Build the tablet app: `make build`. Do this after a fresh clone and after each change in
  `tablet/`: the compiled app is not in git, and the server copies it to the tablet.
- Test: `make test` (one test: `cd tablet && go test -run TestPages`)
- Run: `make start`

`mac/` is the Python MCP server, `tablet/` the Go app. A change in `mac/` takes effect after a restart of Claude Code.

## Code health

- Before committing, run `aihealth delta` and fix new or worsened smells it reports in code you
  touched (exit code 1 = health degraded).
- `aihealth scan .` gives an overview of the codebase.
- Install once per person (needs Python 3.11+), v0.10.0:
  `uv tool install "git+https://github.com/epatel/ai-health@1e84e2788f3c2e715f6c7f25623e5a276b062e4f"`

## Cards

@CARDS.md

### Architecture
- [architecture](cards/architecture.md) — changing an MCP tool, a message between Mac and tablet, page layout, or how Send reaches Claude

### Device
- [tablet-device](cards/tablet-device.md) — running anything on the tablet over SSH, or touching screen, pen, buttons, or starting and stopping apps there

### Testing
- [testing-on-tablet](cards/testing-on-tablet.md) — checking a change on the real tablet, or simulating pen input

When you commit a change that adds non-obvious logic, settles an architectural choice,
or makes a card above wrong, update or add the card in that commit and keep this index
in sync. Proposed diffs and answers need no card edits. Cards stay self-contained: no
card links to another.
