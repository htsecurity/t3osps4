"""The pictures of the two pages: every one is there, is used, says what it shows, is light and carries no hidden data."""
import html
import re
import unittest

from tests.helpers import REPO

PAGES = ("README.md", "README.es.md")
FOLDER = REPO / "docs/images"
MOST = 3_000_000   # bytes
# Where the formats keep the camera, the place, the program or the author.
HIDDEN = (b"Exif\0\0", b"http://ns.adobe.com/", b"<x:xmpmeta", b"Photoshop 3.0", b"tEXt", b"iTXt", b"zTXt", b"eXIf", b"EXIF", b"XMP ")


def shown(page):
    """Address and description of each picture of a page."""
    tags = re.findall(r"<img\b[^>]*>", (REPO / page).read_text(encoding="utf-8"))
    return [(re.search(r'src="([^"]+)"', tag)[1], html.unescape(re.search(r'alt="([^"]*)"', tag)[1])) for tag in tags]


class PicturesTest(unittest.TestCase):
    def test_every_picture_of_a_page_exists_and_is_described(self):
        for page in PAGES:
            for address, description in shown(page):
                with self.subTest(page=page, picture=address):
                    self.assertGreater(len(description), 15)
                    if not address.startswith("https://"):
                        self.assertTrue((REPO / address).is_file())

    def test_no_picture_is_left_over(self):
        used = {address for page in PAGES for address, _ in shown(page)}
        self.assertEqual({f"docs/images/{path.name}" for path in FOLDER.iterdir()} - used, set())

    def test_both_languages_show_the_same(self):
        plain = [[re.sub(r"-(en|es)\.", ".", address) for address, _ in shown(page)] for page in PAGES]
        self.assertEqual(*plain)

    def test_they_are_light_and_carry_nothing_hidden(self):
        for path in FOLDER.iterdir():
            with self.subTest(picture=path.name):
                content = path.read_bytes()
                self.assertLess(len(content), MOST)
                self.assertEqual([mark for mark in HIDDEN if mark in content], [])


if __name__ == "__main__":
    unittest.main()
