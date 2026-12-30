"""Lay out text and pictures as grayscale pages for the tablet's drawing area."""

import dataclasses
import io
import pathlib

from PIL import Image, ImageDraw, ImageFont, ImageOps

WIDTH, HEIGHT = 1404, 1742  # the screen below the toolbar
MARGIN = 70
BODY, HEADING = 44, 62
CHECKBOX = "[ ] "  # start of a line that is an option to tick
BOX, BOX_GAP = 48, 26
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


@dataclasses.dataclass
class Page:
    image: Image.Image
    boxes: list = dataclasses.field(default_factory=list)  # as "boxes" in the show message

    def png(self):
        buf = io.BytesIO()
        self.image.save(buf, format="PNG")
        return buf.getvalue()


class Layout:
    """Fills pages from top to bottom."""

    def __init__(self):
        self.fonts = {size: load_font(size) for size in (BODY, HEADING)}
        self.pages = []
        self.new_page()

    def new_page(self):
        self.pages.append(Page(Image.new("L", (WIDTH, HEIGHT), 255)))
        self.y = MARGIN

    def make_room(self, height):
        if self.y + height > HEIGHT - MARGIN:
            self.new_page()

    def add_line(self, line):
        if line.startswith(CHECKBOX):
            self.add_checkbox(line[len(CHECKBOX):].strip())
        elif line.startswith("# "):
            self.add_text(line[2:], HEADING)
        else:
            self.add_text(line, BODY)

    def add_text(self, text, size, x=MARGIN):
        step = round(size * 1.4)
        for part in wrap(text, self.fonts[size], WIDTH - MARGIN - x):
            self.make_room(step)
            draw = ImageDraw.Draw(self.pages[-1].image)
            draw.text((x, self.y), part, font=self.fonts[size], fill=0)
            self.y += step

    def add_checkbox(self, label):
        x = MARGIN + BOX + BOX_GAP
        lines = len(wrap(label, self.fonts[BODY], WIDTH - MARGIN - x))
        self.make_room(lines * round(BODY * 1.4))  # never split an option over two pages
        top, page = self.y, self.pages[-1]
        box = (MARGIN, top + 5, MARGIN + BOX, top + 5 + BOX)
        ImageDraw.Draw(page.image).rectangle((box[0], box[1], box[2] - 1, box[3] - 1), outline=0, width=4)
        self.add_text(label, BODY, x)
        row = (0, top - 10, WIDTH, self.y + 10)
        page.boxes.append({"box": box, "row": row, "label": label})

    def add_picture(self, picture):
        if self.y > MARGIN:
            self.y += 30
        self.make_room(MIN_PICTURE)
        room = (WIDTH - 2 * MARGIN, HEIGHT - MARGIN - self.y)
        picture = ImageOps.contain(picture, room, Image.Resampling.LANCZOS)
        self.pages[-1].image.paste(to_screen_grays(picture), ((WIDTH - picture.width) // 2, self.y))


def render(text="", image_path=None):
    """Return a list of Pages: the text, then the picture fitted below it."""
    picture = load_picture(image_path) if image_path else None
    layout = Layout()
    if text.strip():
        for line in text.strip("\n").expandtabs(4).split("\n"):
            layout.add_line(line)
    if picture:
        layout.add_picture(picture)
    return layout.pages
