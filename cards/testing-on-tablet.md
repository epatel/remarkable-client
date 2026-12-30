# testing-on-tablet

How to test the drawing app on the real tablet without a person holding the pen.

Running it takes over the tablet's screen for a while, so ask the user first if they have not
asked for it. Check that no session is using it: `systemctl is-active claude-draw`.

## Simulated pen

Events written to `/dev/input/event0` on the tablet arrive as real pen input. Keep one
`ssh ... 'cat > /dev/input/event0'` open and write to its stdin:

```python
def event(*items):  # (type, code, value); ends with a SYN event
    return b"".join(struct.pack("<IIHHi", 0, 0, *i) for i in items) + bytes(16)

def at(x, y):  # screen position to pen axes
    return (3, 0, int((1872 - y) / 1872 * 20967)), (3, 1, int(x / 1404 * 15725))
```

One stroke or tap:

1. `event(*at(x, y), (1, 320, 1))`: pen comes near
2. `event(*at(x, y), (1, 330, 1), (3, 24, 2000))`: pen touches, with pressure
3. `event(*at(x2, y2))` for each further point
4. `event((1, 330, 0), (3, 24, 0))`, then `event((1, 320, 0))`: pen lifts and leaves

- Wait about 10 ms between events. The input buffer is small, and a burst loses events.
- Toolbar buttons are at `y = 65`. Their positions are in `buttons` in `tablet/ui.go`.
- This does not work for the hardware buttons: the app grabs that device, and the kernel then drops
  injected events. A person must test those.

## What to check

- Drive `mac/server.py` as an MCP client over stdio. Channel events are not standard MCP, and client
  libraries may reject them, so read the raw JSON lines.
- `get_drawing` with `crop` false shows the app's own screen while it runs.
- At the end, `systemctl is-active claude-draw xochitl` must say `inactive`, `active`. Check it also
  after `systemctl kill -s KILL claude-draw` and after cutting the SSH connection.
- Delete only the files that the test added to `drawings/`. The others are the user's.
