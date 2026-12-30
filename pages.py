"""Lay out text and pictures as grayscale pages for the tablet's drawing area."""

import io
import pathlib

from PIL import Image, ImageDraw, ImageFont, ImageOps

WIDTH, HEIGHT = 1404, 1742  # the screen below the toolbar
MARGIN = 70
BODY, HEADING = 44, 62
MIN_PICTURE = 600  # start a new page rather than squeeze a picture below this
FONTS = [
    "/System/Library/Fonts/Supplemental/Arial Unicode.ttf",
    "/System/Library/Fonts/Supplemental/Arial.ttf",
]


def load_font(size):
    for path in FONTS:
        if pathlib.Path(path).exists():
            return ImageFont.truetype(path, size)
    return ImageFont.load_default(size)


def wrap(line, font, width):
    """Split a line to fit, breaking inside a word only if it is too long alone."""
    out, current = [], ""
    for word in line.split(" "):
        candidate = f"{current} {word}" if current else word
        if font.getlength(candidate) <= width:
            current = candidate
            continue
        if current:
            out.append(current)
        while font.getlength(word) > width:
            n = len(word)
            while n > 1 and font.getlength(word[:n]) > width:
                n -= 1
            out.append(word[:n])
            word = word[n:]
        current = word
    return out + [current]


def load_picture(path):
    img = ImageOps.exif_transpose(Image.open(path)).convert("RGBA")
    white = Image.new("RGBA", img.size, "white")
    return Image.alpha_composite(white, img).convert("L")


def to_screen_grays(img):
    """Dither to the 16 grays of the screen, so that soft shades don't turn into bands."""
    palette = Image.new("P", (1, 1))
    palette.putpalette([v for i in range(16) for v in (i * 17,) * 3] + [255] * 720)
    dithered = img.convert("RGB").quantize(palette=palette, dither=Image.Dither.FLOYDSTEINBERG)
    return dithered.convert("L")


def render(text="", image_path=None):
    """Return a list of PNG pages: the text, then the picture fitted below it."""
    picture = load_picture(image_path) if image_path else None
    pages = []

    def new_page():
        pages.append(Image.new("L", (WIDTH, HEIGHT), 255))
        return MARGIN

    y = new_page()
    fonts = {BODY: load_font(BODY), HEADING: load_font(HEADING)}
    for line in text.strip("\n").expandtabs(4).split("\n") if text.strip() else []:
        size = BODY
        if line.startswith("# "):
            line, size = line[2:], HEADING
        step = round(size * 1.4)
        for part in wrap(line, fonts[size], WIDTH - 2 * MARGIN):
            if y + step > HEIGHT - MARGIN:
                y = new_page()
            ImageDraw.Draw(pages[-1]).text((MARGIN, y), part, font=fonts[size], fill=0)
            y += step
    if picture:
        if y > MARGIN:
            y += 30
        if HEIGHT - MARGIN - y < MIN_PICTURE:
            y = new_page()
        picture = ImageOps.contain(
            picture, (WIDTH - 2 * MARGIN, HEIGHT - MARGIN - y), Image.Resampling.LANCZOS
        )
        pages[-1].paste(to_screen_grays(picture), ((WIDTH - picture.width) // 2, y))

    out = []
    for page in pages:
        buf = io.BytesIO()
        page.save(buf, format="PNG")
        out.append(buf.getvalue())
    return out
