# tablet-device

What the reMarkable 1 needs from code that uses its screen, input or services.
Checked on firmware 3.30.0.119 (kernel 5.4, armv7l, systemd, BusyBox tools).

## Access

- `root@10.11.99.1` over USB, or its Wi-Fi address from `hosts.local`
  (not in git; the variable `REMARKABLE_HOSTS` overrides it). Key login only from code (`BatchMode=yes`).
- `HostKeyAlias=10.11.99.1` with strict checking is used for every address, so another machine that
  gets the tablet's Wi-Fi address is refused.
- The licenses page in the tablet's settings shows the root password. A screenshot of that page
  leaks it: make sure another page is open before `get_drawing`.

## Replacing the normal app

The normal app is `xochitl.service`. Only one program can own the screen, so it is stopped while
ours runs, as a transient `systemd-run` unit named `claude-draw`.

- `ExecStopPost` starts `xochitl` again, also after a crash or a lost connection.
- `xochitl` may start only 4 times in 10 minutes. After that systemd starts
  `remarkable-fail.service`. Always run `systemctl reset-failed xochitl` before starting it.
- Its loading screen looks like a reboot. `uptime` shows whether it was one.
- By hand: `systemctl stop claude-draw` brings the normal app back.
- The app lives in `/tmp`, which is in memory. Nothing survives a reboot.
- Without `xochitl` the tablet does not go to sleep. The app closes itself after 30 minutes idle.

## Screen

- `/dev/fb0`: RGB565, 1404x1872 visible, 2816 bytes per row (1408 pixels).
- Writing pixels shows nothing until the `MXCFB_SEND_UPDATE` ioctl (`0x4048462E`, 72-byte struct).
- Waveform DU (1) with temperature `0x18` is fast and black/white only: used for ink.
  So the gray pen draws every other pixel black instead of a real gray.
  GC16 (2) is slower with 16 grays: used for everything else. A full update removes ghosting.

## Input

16-byte events: 8 bytes time, `u16` type, `u16` code, `i32` value.

| Device | What | Mapping to the screen |
|---|---|---|
| `/dev/input/event0` | pen, 0-20967 by 0-15725, pressure 0-4095 | sideways: `x = Y/15725*1404`, `y = 1872 - X/20967*1872` |
| `/dev/input/event1` | buttons: left 105, home 102, right 106, power 116 | grabbed, so the system does not also act on them |
| `/dev/input/event2` | touch, 0-767 by 0-1023 | both axes reversed |

Fingers only press toolbar buttons and checkboxes, and are ignored while the pen is near. That is the palm
rejection.
