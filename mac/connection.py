"""Connection to the drawing app on the reMarkable.

The normal reMarkable app is stopped while ours runs and always restarted
afterwards. Ours is copied to the tablet's /tmp, so a reboot removes it.
"""

import asyncio
import base64
import collections
import dataclasses
import datetime
import json
import os
import pathlib

ROOT = pathlib.Path(__file__).resolve().parent.parent  # the project folder
BINARY = ROOT / "tablet" / "build" / "claude-draw"
DRAWINGS = ROOT / "drawings"

HOSTS_FILE = ROOT / "hosts.local"  # not in git


def load_hosts():
    """Addresses to try in order. The default is the USB address of every reMarkable."""
    hosts = os.environ.get("REMARKABLE_HOSTS")
    if not hosts and HOSTS_FILE.exists():
        hosts = HOSTS_FILE.read_text()
    return [h.strip() for h in (hosts or "10.11.99.1").split(",") if h.strip()]


HOSTS = load_hosts()
# known_hosts entry that every address must match, so a different machine
# that happens to get the tablet's Wi-Fi address is refused.
HOST_KEY_ALIAS = os.environ.get("REMARKABLE_HOST_KEY_ALIAS", "10.11.99.1")

# ExecStopPost runs however the app ends, including a crash. reset-failed clears
# the normal app's limit of 4 starts in 10 minutes, which would otherwise put the
# tablet on its failure screen. The app also closes itself when idle.
LAUNCH = (
    "exec systemd-run --quiet --pipe --wait --collect --unit=claude-draw "
    "-p RuntimeMaxSec=8h -p TimeoutStopSec=10 "
    "-p 'ExecStartPre=systemctl stop xochitl.service' "
    "-p 'ExecStopPost=systemctl reset-failed xochitl.service' "
    "-p 'ExecStopPost=systemctl start --no-block xochitl.service' "
    "/tmp/claude-draw"
)
DEPLOY = (
    "if systemctl is-active --quiet claude-draw; then "
    "echo 'the drawing app is already open from another session' >&2; exit 3; fi; "
    "rm -f /tmp/claude-draw && cat > /tmp/claude-draw && chmod 700 /tmp/claude-draw"
)


class TabletError(Exception):
    pass


@dataclasses.dataclass
class Drawing:
    path: pathlib.Path
    page: int
    on_reply: bool
    ticked: list | None = None  # labels of the ticked boxes; None if the page has no boxes


def ssh(host, command):
    return [
        "ssh", "-T",
        "-o", "BatchMode=yes",
        "-o", "ConnectTimeout=4",
        "-o", "ServerAliveInterval=5",
        "-o", "StrictHostKeyChecking=yes",
        "-o", f"HostKeyAlias={HOST_KEY_ALIAS}",
        f"root@{host}",
        command,
    ]


class Tablet:
    def __init__(self, on_unclaimed):
        """on_unclaimed(drawing) is awaited when Send is pressed and nobody waits."""
        self.on_unclaimed = on_unclaimed
        self.pending = collections.deque()
        self.unsent = []  # saved when the app closed, not yet reported
        self.waiters = 0
        self.changed = asyncio.Condition()
        self.opening = asyncio.Lock()
        self.app = None
        self.reader = None
        self.log = collections.deque(maxlen=10)

    @property
    def is_open(self):
        return self.reader is not None and not self.reader.done()

    async def open(self):
        async with self.opening:
            if self.is_open:
                return
            host = await self._deploy()
            self.log.clear()
            self.app = await asyncio.create_subprocess_exec(
                *ssh(host, LAUNCH),
                stdin=asyncio.subprocess.PIPE,
                stdout=asyncio.subprocess.PIPE,
                stderr=asyncio.subprocess.PIPE,
                limit=64 << 20,  # a drawing arrives as one long line
                start_new_session=True,  # Ctrl-C in Claude Code must not close it
            )
            ready = asyncio.get_running_loop().create_future()
            self.reader = asyncio.create_task(self._read(self.app, ready))
            try:
                await asyncio.wait_for(ready, 20)
            except (asyncio.TimeoutError, TabletError):
                await self.close()
                raise TabletError(
                    "The drawing app did not start on the tablet.\n" + "\n".join(self.log)
                ) from None

    async def _deploy(self):
        errors = []
        for host in HOSTS:
            proc = await asyncio.create_subprocess_exec(
                *ssh(host, DEPLOY),
                stdin=asyncio.subprocess.PIPE,
                stdout=asyncio.subprocess.DEVNULL,
                stderr=asyncio.subprocess.PIPE,
            )
            try:
                _, err = await asyncio.wait_for(proc.communicate(BINARY.read_bytes()), 30)
            except asyncio.TimeoutError:
                proc.kill()
                errors.append(f"{host}: timed out")
                continue
            if proc.returncode == 0:
                return host
            errors.append(f"{host}: {err.decode(errors='replace').strip()}")
            if proc.returncode == 3:
                break
        raise TabletError(
            "Could not open the drawing app. Is the tablet awake and connected?\n"
            + "\n".join(errors)
        )

    async def _read(self, app, ready):
        async def read_log():
            async for line in app.stderr:
                self.log.append(line.decode(errors="replace").rstrip())

        logs = asyncio.create_task(read_log())
        try:
            async for line in app.stdout:
                message = json.loads(line)
                if message["type"] == "ready":
                    if not ready.done():
                        ready.set_result(None)
                elif message["type"] in ("drawing", "unsent"):
                    await self._received(message)
        finally:
            app.stdin.close()
            await app.wait()
            await logs
            if not ready.done():
                ready.set_exception(TabletError("closed"))
            asyncio.create_task(self._notify())

    async def _notify(self):
        async with self.changed:
            self.changed.notify_all()

    async def _received(self, message):
        DRAWINGS.mkdir(exist_ok=True)
        name = datetime.datetime.now().strftime("%Y%m%d-%H%M%S-%f")
        drawing = Drawing(
            DRAWINGS / f"{name}.png",
            message["page"],
            message.get("on_reply", False),
            message.get("ticked"),
        )
        drawing.path.write_bytes(base64.b64decode(message["png"]))
        if message["type"] == "unsent":
            self.unsent.append(drawing)
            return
        self.pending.append(drawing)
        if self.waiters:
            await self._notify()
        else:
            await self.send({"type": "status", "text": "Queued for Claude"})
            await self.on_unclaimed(drawing)

    async def send(self, message):
        try:
            self.app.stdin.write(json.dumps(message).encode() + b"\n")
            await self.app.stdin.drain()
        except (ConnectionError, RuntimeError):
            raise TabletError("The connection to the tablet was lost.") from None

    async def wait_for_drawing(self, timeout):
        """Return the next sent drawing, or None on timeout or when the app closes."""
        self.waiters += 1
        try:
            async with self.changed:
                await asyncio.wait_for(
                    self.changed.wait_for(lambda: self.pending or not self.is_open), timeout
                )
        except asyncio.TimeoutError:
            pass
        finally:
            self.waiters -= 1
        if not self.pending:
            return None
        drawing = self.pending.popleft()
        if self.is_open:
            try:
                await self.send({"type": "status", "text": "Claude is looking"})
            except TabletError:
                pass  # we still have the drawing
        return drawing

    async def close(self):
        if self.reader is None:
            return
        self.app.stdin.close()  # tells the app to exit
        try:
            await asyncio.wait_for(asyncio.shield(self.reader), 12)
        except asyncio.TimeoutError:
            self.app.kill()
            await self.reader
