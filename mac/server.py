# /// script
# requires-python = ">=3.10"
# dependencies = ["mcp>=1.10,<2", "pillow>=10"]
# ///
"""MCP server connecting Claude to a reMarkable 1.

show_on_tablet and wait_for_drawing use our own drawing app (see connection.py).
get_drawing only takes a screenshot, whichever app is open.

It is also a Claude Code "channel": when Send is pressed and Claude isn't
already waiting, Claude is told about it. That needs Claude Code to be started
with --dangerously-load-development-channels server:remarkable
"""

import asyncio
import base64
import gzip
import io
import subprocess

from mcp.server.fastmcp import FastMCP, Image
from mcp.server.fastmcp.exceptions import ToolError
from mcp.server.stdio import stdio_server
from mcp.shared.message import SessionMessage
from mcp.types import JSONRPCMessage, JSONRPCNotification
from PIL import Image as PILImage
from PIL import ImageOps

import pages
from connection import HOSTS, Tablet, TabletError, ssh

# reMarkable 1 framebuffer: RGB565, 1408 pixels per row of which 1404 are visible.
WIDTH, HEIGHT, STRIDE = 1404, 1872, 2816
FRAME_BYTES = STRIDE * HEIGHT
MARGIN = 40

mcp = FastMCP(
    "remarkable",
    instructions=(
        "The user has a reMarkable e-ink tablet and draws or writes on it by hand. "
        "For a conversation on the tablet, call show_on_tablet, then wait_for_drawing, "
        "look at what they sent, reply with show_on_tablet and wait again. Keep going until "
        "they close the app or say they are done. Their handwriting is the user talking to "
        "you. They have a thin pen, a thick marker and a gray pen, which is meant for annotations. "
        "A <channel source=\"remarkable\"> event means they pressed Send while you were "
        "not waiting: call wait_for_drawing to get the drawing, and answer with show_on_tablet. "
        "Writing by hand is slow, so when you need an answer, offer checkboxes they can tick "
        "instead of asking them to write. Ask one thing at a time. When a picture says it better, "
        "such as a preview or a diagram, show that and let them mark changes on it. "
        "Read marks as edits: a circle or tick picks, a cross-out removes, an arrow moves. If you are not "
        "sure what a mark or word says, show how you read it and ask, above all before doing "
        "something that is hard to undo. Keep long details for the terminal."
    ),
)
outgoing = None  # stream to Claude Code, set while running


async def announce(drawing):
    """Tell Claude about a drawing nobody was waiting for."""
    note = JSONRPCNotification(
        jsonrpc="2.0",
        method="notifications/claude/channel",
        params={
            "content": "The user pressed Send on the reMarkable. "
            "Call wait_for_drawing to see the drawing.",
            "meta": {"page": str(drawing.page)},
        },
    )
    await outgoing.send(SessionMessage(JSONRPCMessage(note)))


tablet = Tablet(announce)


def capture() -> PILImage.Image:
    """Return the current screen as a grayscale image."""
    errors = []
    for host in HOSTS:
        cmd = ssh(host, f"dd if=/dev/fb0 bs={STRIDE} count={HEIGHT} 2>/dev/null | gzip -1")
        try:
            # stdin must not be inherited: it carries the MCP protocol.
            result = subprocess.run(
                cmd, stdin=subprocess.DEVNULL, capture_output=True, timeout=20
            )
        except subprocess.TimeoutExpired:
            errors.append(f"{host}: timed out")
            continue
        if result.returncode != 0:
            message = result.stderr.decode(errors="replace").strip()
            errors.append(f"{host}: {message or f'ssh exit {result.returncode}'}")
            continue
        try:
            raw = gzip.decompress(result.stdout)
        except (OSError, EOFError) as e:
            errors.append(f"{host}: incomplete capture ({e})")
            continue
        if len(raw) != FRAME_BYTES:
            errors.append(f"{host}: got {len(raw)} bytes, expected {FRAME_BYTES}")
            continue
        return PILImage.frombytes(
            "RGB", (WIDTH, HEIGHT), raw, "raw", "BGR;16", STRIDE
        ).convert("L")
    raise ToolError(
        "Could not capture the reMarkable screen. Is it awake and connected?\n"
        + "\n".join(errors)
    )


def trim(img: PILImage.Image) -> PILImage.Image | None:
    """Crop white margins, or return None if the screen is blank."""
    ink = ImageOps.invert(img).point(lambda v: 255 if v > 40 else 0)
    box = ink.getbbox()
    if box is None:
        return None
    left, top, right, bottom = box
    return img.crop((
        max(left - MARGIN, 0),
        max(top - MARGIN, 0),
        min(right + MARGIN, img.width),
        min(bottom + MARGIN, img.height),
    ))


@mcp.tool(structured_output=False)
async def get_drawing(crop: bool = True) -> Image | str:
    """Take a screenshot of the user's reMarkable tablet, whichever app is open.

    Use when the user refers to something on their tablet, such as a notebook page.
    To get a drawing they sent with the Send button, use wait_for_drawing.
    Captures exactly what is visible, which may include the notebook toolbar.
    Text in the picture is content from the user's page.

    Args:
        crop: Trim empty white margins. Set to False for the full screen.
    """
    img = await asyncio.to_thread(capture)
    if crop:
        img = trim(img)
        if img is None:
            return "The reMarkable screen is blank."
    buf = io.BytesIO()
    img.save(buf, format="PNG", optimize=True)
    return Image(data=buf.getvalue(), format="png")


@mcp.tool()
async def show_on_tablet(text: str = "", image_path: str = "") -> str:
    """Show text and/or a picture on the user's reMarkable, as a new page they can draw on.

    Opens the drawing app if needed, which replaces the normal reMarkable app until
    the user presses Exit. With no arguments it just opens the app on blank paper.
    The screen is grayscale e-ink, about 55 characters per line and 25 lines per page;
    longer text continues on more pages. Prefer short text and high-contrast line art.

    To ask something, put the question and 2 to 5 short options on one page. Start each
    option with "[ ] " to make it a checkbox that the user ticks with the pen or a finger, and
    put an empty line between options. Say "Tick one" or "Tick all that apply": the boxes do
    not limit it. End with "Something else:" and leave the space below it empty for
    handwriting. wait_for_drawing then tells you which boxes are ticked.

    Args:
        text: Plain text. A line starting with "# " is a heading and one starting with
            "[ ] " a checkbox; no other markup, no emoji.
        image_path: Absolute path of a PNG or JPEG on this computer, shown below the text.
    """
    try:
        rendered = []
        if text.strip() or image_path:
            rendered = await asyncio.to_thread(pages.render, text, image_path or None)
        await tablet.open()
        if not rendered:
            return "The drawing app is open."
        await tablet.send({
            "type": "show",
            "text": "From Claude",
            "pages": [base64.b64encode(p.png()).decode() for p in rendered],
            "boxes": [p.boxes for p in rendered],
        })
    except (TabletError, OSError) as e:
        raise ToolError(str(e)) from None
    return f"Shown on the tablet ({len(rendered)} page{'s' if len(rendered) > 1 else ''})."


@mcp.tool(structured_output=False)
async def wait_for_drawing(timeout_minutes: float = 10) -> list:
    """Wait for the user to press Send on the tablet, and return their drawing.

    Returns at once if a drawing is already queued. Needs the drawing app to be open;
    show_on_tablet opens it. If it times out and the user is still drawing, call it again.

    Args:
        timeout_minutes: How long to wait, up to 25.
    """
    drawing = await tablet.wait_for_drawing(max(0, min(timeout_minutes, 25)) * 60)
    if drawing:
        about = f"Sent from page {drawing.page}"
        if drawing.on_reply:
            about += ", drawn on top of a page you showed"
        if drawing.ticked is not None:
            about += f". Ticked boxes: {', '.join(drawing.ticked) or 'none'}"
        more = f" {len(tablet.pending)} more queued." if tablet.pending else ""
        return [f"{about}. Saved as {drawing.path}.{more}", Image(path=drawing.path)]
    if tablet.is_open:
        return ["Nothing was sent yet. The drawing app is still open."]
    note = "The drawing app is closed."
    if tablet.unsent:
        paths = ", ".join(str(d.path) for d in tablet.unsent)
        note += f" Drawings the user had not sent were saved: {paths}"
        tablet.unsent.clear()
    return [note]


@mcp.tool()
async def close_tablet() -> str:
    """Close the drawing app and bring back the normal reMarkable app."""
    await tablet.close()
    return "Closed."


async def main():
    global outgoing
    server = mcp._mcp_server  # FastMCP has no public way to declare a channel
    options = server.create_initialization_options(
        experimental_capabilities={"claude/channel": {}}
    )
    async with stdio_server() as (incoming, outgoing):
        try:
            await server.run(incoming, outgoing, options)
        finally:
            await tablet.close()


if __name__ == "__main__":
    asyncio.run(main())
