"""Generate seac.otf, a CFF test font whose accented glyph is drawn with the
four-argument form of the Type 2 endchar operator (the old seac composition).

Glyphs, all 600 units wide on a 1000-unit em:

  .notdef     empty
  e           a 400x400 box at (100, 0)          -- the seac base, StandardEncoding code 101
  dieresis    two 100x100 boxes at y=700         -- the seac accent, StandardEncoding code 200
  edieresis   endchar 0 0 101 200                -- composed, accent where it was designed
  eacute      endchar 150 -250 101 200           -- composed, accent displaced by adx/ady
  ecaron      a 200x100 box at (200, 700)        -- a control: an outline of its own

Run:  python3 mkseac.py seac.otf
"""

import sys

from fontTools.fontBuilder import FontBuilder
from fontTools.misc.psCharStrings import T2CharString
from fontTools.pens.t2CharStringPen import T2CharStringPen

WIDTH = 600


def box(pen, x, y, w, h):
    pen.moveTo((x, y))
    pen.lineTo((x + w, y))
    pen.lineTo((x + w, y + h))
    pen.lineTo((x, y + h))
    pen.closePath()


def charstring(draw):
    pen = T2CharStringPen(WIDTH, None)
    draw(pen)
    return pen.getCharString()


def main(out):
    order = [".notdef", "e", "dieresis", "edieresis", "eacute", "ecaron"]
    fb = FontBuilder(unitsPerEm=1000, isTTF=False)
    fb.setupGlyphOrder(order)
    fb.setupCharacterMap(
        {0x65: "e", 0xA8: "dieresis", 0xEB: "edieresis", 0xE9: "eacute", 0x11B: "ecaron"}
    )

    strings = {
        ".notdef": charstring(lambda p: None),
        "e": charstring(lambda p: box(p, 100, 0, 400, 400)),
        "dieresis": charstring(lambda p: (box(p, 150, 700, 100, 100), box(p, 350, 700, 100, 100))),
        # adx=0 ady=0 bchar=101 ('e') achar=200 ('dieresis'), then endchar.
        "edieresis": T2CharString(program=[0, 0, 101, 200, "endchar"]),
        # The same, with the accent displaced, so a test can tell a translation from a copy.
        "eacute": T2CharString(program=[150, -250, 101, 200, "endchar"]),
        "ecaron": charstring(lambda p: box(p, 200, 700, 200, 100)),
    }

    fb.setupCFF("SeacTest", {"FullName": "Seac Test"}, strings, {})
    fb.setupHorizontalMetrics({g: (WIDTH, 0) for g in order})
    fb.setupHorizontalHeader(ascent=800, descent=-200)
    fb.setupNameTable({"familyName": "Seac Test", "styleName": "Regular"})
    fb.setupOS2(sTypoAscender=800, sTypoDescender=-200, usWinAscent=800, usWinDescent=200)
    fb.setupPost()
    fb.save(out)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "seac.otf")
