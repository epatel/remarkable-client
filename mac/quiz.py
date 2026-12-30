# /// script
# requires-python = ">=3.10"
# dependencies = ["pillow>=10"]
# ///
"""Run a quiz on the reMarkable, without Claude: quiz.py [name of a file in quizzes/]

Each question is a page with checkboxes. The next page starts with the right answer.
Photos come from Wikimedia Commons the first time, and are kept in quizzes/images/.
"""

import asyncio
import base64
import html
import io
import json
import pathlib
import re
import sys
import time
import urllib.parse
import urllib.request

from PIL import Image, ImageOps

import pages
from connection import ROOT, Tablet, TabletError

QUIZZES = ROOT / "quizzes"
IMAGES = QUIZZES / "images"  # not in git
COMMONS = "https://commons.wikimedia.org/w/api.php?"
WAIT = 25 * 60


def get(url, tries=3):
    request = urllib.request.Request(url, headers={"User-Agent": "remarkable-quiz/1.0"})
    try:
        with urllib.request.urlopen(request, timeout=10) as response:
            return response.read()
    except OSError:
        if tries == 1:
            raise
        time.sleep(1)
        return get(url, tries - 1)


def photo_path(name):
    return IMAGES / f"{pathlib.Path(name).stem}.png"


def fetch_photos(names):
    """Download the photos that are missing, each with a text file that credits it."""
    missing = [n for n in names if not photo_path(n).with_suffix(".txt").exists()]
    if not missing:
        return
    IMAGES.mkdir(exist_ok=True)
    query = {
        "action": "query", "format": "json", "formatversion": 2, "prop": "imageinfo",
        "iiprop": "url|extmetadata", "iiurlwidth": 960,
        "titles": "|".join(f"File:{n}" for n in missing),
    }
    found = json.loads(get(COMMONS + urllib.parse.urlencode(query)))["query"]["pages"]
    info = {p["title"].removeprefix("File:"): p["imageinfo"][0] for p in found if "imageinfo" in p}
    for name in missing:
        photo = info[name.replace("_", " ")]
        save_photo(photo_path(name), get(photo["thumburl"]))
        photo_path(name).with_suffix(".txt").write_text(credit(photo["extmetadata"]))


def save_photo(path, data):
    """Save as grayscale, with the dark parts lifted because e-ink shows them too dark."""
    img = ImageOps.autocontrast(Image.open(io.BytesIO(data)).convert("L"), cutoff=1)
    img.point(lambda v: int(255 * (v / 255) ** 0.75)).save(path)


def credit(metadata):
    artist = html.unescape(re.sub(r"<[^>]+>", "", metadata["Artist"]["value"]))
    return f"{' '.join(artist.split())} ({metadata['LicenseShortName']['value']})"


class Quiz:
    def __init__(self, questions):
        self.questions = questions
        self.answers = {}  # number of the question: number of the chosen option

    @property
    def is_done(self):
        return len(self.answers) == len(self.questions)

    def is_right(self, n):
        return self.answers[n] == self.questions[n]["answer"]

    def right_option(self, n):
        return self.questions[n]["options"][self.questions[n]["answer"]]

    def feedback(self, n):
        verdict = "Rätt!" if self.is_right(n) else f"Inte riktigt. Rätt svar: {self.right_option(n)}."
        return f"{verdict} {self.questions[n]['why']}"

    def question_page(self, n):
        question = self.questions[n]
        intro = self.feedback(n - 1) if n else "Kryssa i ett svar och tryck på Send."
        title = f"# {n + 1}/{len(self.questions)}. {question['question']}"
        options = [f"[ ] {option}" for option in question["options"]]
        photo = question.get("photo")
        return message("\n\n".join([intro, title, *options]), photo and photo_path(photo), n)

    def result_page(self):
        wrong = [n for n in sorted(self.answers) if not self.is_right(n)]
        total = len(self.questions)
        parts = [self.feedback(total - 1), f"# Du fick {total - len(wrong)} av {total} rätt"]
        if wrong:
            lines = [f"{n + 1}. {self.questions[n]['question']} {self.right_option(n)}" for n in wrong]
            parts.append("Repetera gärna:\n" + "\n".join(lines))
        parts.append("Tryck på Exit när du är klar.")
        photos = [q["photo"] for q in self.questions if "photo" in q]
        if photos:
            credits = [photo_path(p).with_suffix(".txt").read_text() for p in photos]
            parts.append("Foton från Wikimedia Commons: " + ", ".join(dict.fromkeys(credits)))
        return message("\n\n".join(parts))

    def take(self, ticked):
        """Record a sent answer. Returns why it does not count, or None."""
        if len(ticked or []) != 1:
            return "Kryssa i en ruta"
        n, option = map(int, ticked[0].split(":"))
        if n in self.answers:  # Send pressed twice, or on an earlier page
            return "Redan besvarad"
        self.answers[n] = option
        return None


def message(text, image_path=None, n=None):
    rendered = pages.render(text, image_path)
    for i, box in enumerate(b for page in rendered for b in page.boxes):
        box["label"] = f"{n}:{i}"  # comes back with the drawing, so we know which question it is
    return {
        "type": "show",
        "text": "Quiz",
        "pages": [base64.b64encode(page.png()).decode() for page in rendered],
        "boxes": [page.boxes for page in rendered],
    }


async def ignore(drawing):
    """Drawings sent while we are not waiting stay queued."""


async def play(quiz, tablet):
    await tablet.send(quiz.question_page(0))
    while not quiz.is_done:
        drawing = await tablet.wait_for_drawing(WAIT)
        if not drawing:
            return
        problem = quiz.take(drawing.ticked)
        if problem:
            await tablet.send({"type": "status", "text": problem})
        elif not quiz.is_done:
            await tablet.send(quiz.question_page(len(quiz.answers)))
    await tablet.send(quiz.result_page())
    await tablet.wait_for_drawing(WAIT)


async def run(quiz):
    tablet = Tablet(ignore)
    await tablet.open()
    print("The quiz is open on the tablet.")
    try:
        await play(quiz, tablet)
    finally:
        await tablet.close()
    right = sum(map(quiz.is_right, quiz.answers))
    print(f"{right} right of {len(quiz.answers)} answered, {len(quiz.questions)} questions.")


def choose():
    names = sorted(path.stem for path in QUIZZES.glob("*.json"))
    for i, name in enumerate(names, 1):
        print(i, name)
    return names[int(input(">>> ")) - 1]


def main():
    name = sys.argv[1] if len(sys.argv) > 1 else choose()
    questions = json.loads((QUIZZES / f"{name}.json").read_text())
    try:
        fetch_photos([q["photo"] for q in questions if "photo" in q])
    except OSError as e:
        sys.exit(f"Could not download the photos, try again: {e}")
    try:
        asyncio.run(run(Quiz(questions)))
    except TabletError as e:
        sys.exit(str(e))


if __name__ == "__main__":
    main()
