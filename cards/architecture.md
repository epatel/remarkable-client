# architecture

How the Mac side and the tablet side fit together, and the messages between them.

```mermaid
flowchart LR
    CC[Claude Code] <-->|MCP over stdio| S[mac/server.py]
    S --> P[mac/pages.py]
    S <--> T[mac/connection.py]
    T <-->|JSON lines over one SSH connection| A[claude-draw on the tablet]
    S -->|screenshot over SSH| F["/dev/fb0"]
```

## Parts

- `mac/server.py`: the MCP tools. `show_on_tablet`, `wait_for_drawing` and `close_tablet` use the
  drawing app. `get_drawing` is separate: a screenshot of whatever is on screen, with any app.
- `mac/connection.py`: copies the app to the tablet, starts it, holds the connection, queues drawings.
- `mac/pages.py`: lays out Claude's text and pictures as page images on the Mac. The tablet only
  receives finished pictures, so layout and font changes need no new tablet build. The fonts are
  macOS system fonts, and they have no emoji.
- `mac/quiz.py`: runs a quiz from `quizzes/*.json` on the tablet without Claude (`make quiz`). It uses
  `connection.py` and `pages.py` as the server does. In a question, `answer` is the index of the right
  option, and `photo` is optional: a file name on Wikimedia Commons.
- `tablet/`: the drawing app in Go. `ui.go` is drawing and pages. `app.go` is the event loop and
  what each pen, finger, button and message event does. Both also run in tests on the Mac, so keep
  device access out of them. `device_linux.go` is screen and input. `main_linux.go` opens the
  devices and the connection, and starts the loop.

The Mac always opens the connection. The tablet can be on another network behind a router, so it
may not be able to reach the Mac, and it needs no extra open port.

## Registration

`make install` registers `mac/server.py` at user scope under the name `remarkable`, so every project
has it. In this repo `.mcp.json` uses the same name and takes precedence. Keep the two names equal:
the start flag `server:remarkable` refers to them. The server runs from this folder with any working
directory, so find its files from `ROOT`, never from the current directory.

## Messages

One JSON object per line on the app's stdin and stdout. `png` and `pages` are base64.

| Direction | `type` | Other fields |
|---|---|---|
| tablet to Mac | `ready` | sent once, when the screen is up |
| tablet to Mac | `drawing` | `png`, `page`, `on_reply` (drawn on a page from Claude), `ticked` (labels of ticked boxes, absent if the page has none); Send was pressed |
| tablet to Mac | `unsent` | same as `drawing`; ink that was never sent, delivered when the app closes |
| Mac to tablet | `show` | `pages` (PNG, 1404x1742), `boxes` (for each page a list of `box`, `row`, `label`), `text` (toolbar status) |
| Mac to tablet | `status` | `text`; about 18 characters fit |

The app is copied over at every start, so both sides always have the same version. Change them
together; there is no version handling. Stdout is the protocol: the app logs to stderr.

## Checkboxes

A text line that starts with `[ ] ` is a checkbox. The Mac draws the empty box and the label into
the page picture, and sends their areas in `boxes`. The tablet draws only the tick.

- The pen ticks on the box only, so it can still write or circle next to it. A finger ticks
  anywhere on the row, but only with a short tap, because a longer touch may be a palm.
- A press on a box is an op like a stroke, and the ticked state is derived from the ops. That is why
  Undo and Clear work on it.
- Ticks are drawn on top of all ink. The eraser does not wipe one out, it unticks the box when it
  lands on it. So the picture and `ticked` always agree.

## How a drawing reaches Claude

- If `wait_for_drawing` is waiting, it returns the drawing.
- Otherwise the drawing is queued and a `notifications/claude/channel` event tells Claude to call
  `wait_for_drawing`. Claude Code drops these events silently unless it was started with
  `--dangerously-load-development-channels server:remarkable`. The queue still holds the drawing.

## Invariants

- A page from Claude never replaces the user's page. It is added, and waits until the pen is lifted.
  Only blank paper that was never drawn on, at the end, gives up its place.
- Closing the connection closes the app. That is also how the server stops it.
- Every received drawing is saved in `drawings/`, which is not in git.
- If the connection drops, unsent ink on the tablet is lost.
