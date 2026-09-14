// Copyright (c) 2026 by Richard A. Wilkes. All rights reserved.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, version 2.0. If a copy of the MPL was not distributed with
// this file, You can obtain one at http://mozilla.org/MPL/2.0/.
//
// This Source Code Form is "Incompatible With Secondary Licenses", as
// defined by the Mozilla Public License, version 2.0.

// Accented characters composed with the Type 2 'endchar' operator.
//
// A CFF glyph may be drawn as "take that glyph, put this accent on top of it" rather than as an outline of its own: the
// endchar operator accepts four arguments (adx, ady, bchar, achar), naming two glyphs by their Adobe StandardEncoding
// code, and means exactly what the Type 1 seac operator meant. The Type 2 charstring specification keeps it for
// backwards compatibility and deprecates it, but real fonts still ship glyphs drawn that way -- PragmataPro builds the
// Cyrillic io (U+0451) as a Latin e with a dieresis over it, for instance.
//
// go-text/typesetting's charstring interpreter reads any stack left at endchar as the optional width and stops, so such
// a glyph comes back with no segments at all and renders as nothing. FreeType composes it (cff_operator_seac), which is
// why the same font draws the character everywhere else. This file is the composition, applied where an outline comes
// back empty.

package font

import (
	"sync"

	tsfont "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/cff"
	"github.com/go-text/typesetting/font/opentype"
)

// seac is one decoded four-argument endchar: the two component glyphs and the displacement of the accent.
type seac struct {
	adx, ady     float32
	bchar, achar byte
}

// seacOutline composes gid's outline from its endchar components, and reports false for a glyph that is not built that
// way -- which is nearly all of them, including every glyph of a TrueType face.
//
// The composition is not nested: a component that is itself drawn with endchar contributes nothing, which is FreeType's
// rule too ("the seac operator must not be nested"). Neither is it applied to a glyph that already has an outline, so
// the cost falls only on glyphs that would otherwise have drawn as blank.
func (t *Typeface) seacOutline(gid opentype.GID) (tsfont.GlyphOutline, bool) {
	if !t.hasCFF {
		return tsfont.GlyphOutline{}, false
	}
	cs := t.charstring(gid)
	if cs == nil {
		return tsfont.GlyphOutline{}, false
	}
	s, ok := decodeSeac(cs)
	if !ok {
		return tsfont.GlyphOutline{}, false
	}
	base, ok := t.componentOutline(s.bchar)
	if !ok {
		return tsfont.GlyphOutline{}, false
	}
	accent, ok := t.componentOutline(s.achar)
	if !ok {
		return tsfont.GlyphOutline{}, false
	}

	return composeSeac(base, accent, s.adx, s.ady), true
}

// composeSeac lays the accent over the base, displaced by adx/ady.
//
// The Type 1 operator also corrected for the difference between the accent's own left sidebearing and the one given to
// seac; a Type 2 charstring has no sidebearing to correct with, so the displacement is used as it stands, which is what
// FreeType does for this form (it passes asb = 0). Neither outline is modified: both belong to the face's own glyph
// data, and translating in place would move the accent for every glyph that uses it and every time it is drawn.
func composeSeac(base, accent tsfont.GlyphOutline, adx, ady float32) tsfont.GlyphOutline {
	out := tsfont.GlyphOutline{Segments: make([]opentype.Segment, 0, len(base.Segments)+len(accent.Segments))}
	out.Segments = append(out.Segments, base.Segments...)
	for _, seg := range accent.Segments {
		// seg is a copy, and Args is an array rather than a slice, so this moves the copy alone.
		for i := range seg.Args {
			seg.Args[i].X += adx
			seg.Args[i].Y += ady
		}
		out.Segments = append(out.Segments, seg)
	}
	return out
}

// componentOutline resolves a StandardEncoding code to a glyph of this face and returns its raw outline. The lookup
// goes code -> glyph name -> the face's own charset, which is the mapping the operator is defined in terms of.
func (t *Typeface) componentOutline(code byte) (tsfont.GlyphOutline, bool) {
	name := standardEncodingNames[code]
	if name == "" {
		return tsfont.GlyphOutline{}, false
	}
	gid, ok := t.glyphNamed(name)
	if !ok {
		return tsfont.GlyphOutline{}, false
	}
	t.faceMu.Lock()
	out, ok := t.face.GlyphDataOutline(gid)
	t.faceMu.Unlock()
	if !ok || len(out.Segments) == 0 {
		return tsfont.GlyphOutline{}, false
	}
	return out, true
}

// charstring returns gid's raw CFF charstring, or nil when the face has none to give.
//
// The CFF table is parsed on first use and not before: the charstrings are needed only to recognize this one operator,
// and a face that never draws a blank glyph never pays for them. The parse hands back sub-slices of the font data the
// typeface already holds, so what is retained is the index of them rather than a second copy of the font.
func (t *Typeface) charstring(gid opentype.GID) []byte {
	t.charstringsOnce.Do(func() {
		if len(t.cffRaw) == 0 {
			return
		}
		parsed, err := cff.Parse(t.cffRaw)
		if err != nil {
			return
		}
		t.charstrings = parsed.Charstrings
	})
	if int(gid) >= len(t.charstrings) {
		return nil
	}
	return t.charstrings[gid]
}

// glyphNamed maps a PostScript glyph name to its glyph index. The face's names are indexed on first use, since the
// only lookup that goes this way is this one.
func (t *Typeface) glyphNamed(name string) (opentype.GID, bool) {
	t.glyphNamesOnce.Do(func() {
		t.glyphNames = make(map[string]opentype.GID, t.nGlyphs)
		t.faceMu.Lock()
		defer t.faceMu.Unlock()
		for gid := range t.nGlyphs {
			if n := t.face.GlyphName(opentype.GID(gid)); n != "" {
				if _, exists := t.glyphNames[n]; !exists { // the first glyph of a name wins, as the charset orders them
					t.glyphNames[n] = opentype.GID(gid)
				}
			}
		}
	})
	gid, ok := t.glyphNames[name]
	return gid, ok
}

// decodeSeac reads a charstring that is nothing but operands followed by endchar, and reports the four-argument form.
//
// Anything else is rejected rather than interpreted: a charstring that draws, hints, or calls a subroutine is a glyph
// with an outline of its own and is not this operator, and the operands of a genuine seac are always literal. That
// keeps this a recognizer rather than a second charstring interpreter running beside the real one.
func decodeSeac(cs []byte) (seac, bool) {
	var stack [48]float32
	n := 0
	for i := 0; i < len(cs); {
		b := cs[i]
		switch {
		case b == 14: // endchar
			// Four arguments, optionally preceded by the glyph's width.
			if i != len(cs)-1 || (n != 4 && n != 5) {
				return seac{}, false
			}
			args := stack[n-4 : n]
			if args[2] < 0 || args[2] > 255 || args[3] < 0 || args[3] > 255 {
				return seac{}, false
			}
			return seac{adx: args[0], ady: args[1], bchar: byte(args[2]), achar: byte(args[3])}, true
		case b == 28: // a 16-bit signed integer
			if i+2 >= len(cs) || n >= len(stack) {
				return seac{}, false
			}
			stack[n] = float32(int16(uint16(cs[i+1])<<8 | uint16(cs[i+2])))
			n++
			i += 3
		case b >= 32 && b <= 246:
			if n >= len(stack) {
				return seac{}, false
			}
			stack[n] = float32(int(b) - 139)
			n++
			i++
		case b >= 247 && b <= 250:
			if i+1 >= len(cs) || n >= len(stack) {
				return seac{}, false
			}
			stack[n] = float32((int(b)-247)*256 + int(cs[i+1]) + 108)
			n++
			i += 2
		case b >= 251 && b <= 254:
			if i+1 >= len(cs) || n >= len(stack) {
				return seac{}, false
			}
			stack[n] = float32(-(int(b)-251)*256 - int(cs[i+1]) - 108)
			n++
			i += 2
		case b == 255: // a 16.16 fixed-point number
			if i+4 >= len(cs) || n >= len(stack) {
				return seac{}, false
			}
			v := int32(uint32(cs[i+1])<<24 | uint32(cs[i+2])<<16 | uint32(cs[i+3])<<8 | uint32(cs[i+4]))
			stack[n] = float32(v) / 65536
			n++
			i += 5
		default:
			return seac{}, false // any other operator: this glyph draws something of its own
		}
	}
	return seac{}, false
}

// seacState is the lazily-built state the composition needs, kept out of the Typeface's hot fields.
type seacState struct {
	glyphNames      map[string]opentype.GID
	cffRaw          []byte // the raw 'CFF ' table, a view into the typeface's own font data
	charstrings     [][]byte
	charstringsOnce sync.Once
	glyphNamesOnce  sync.Once
}

// standardEncodingNames is Adobe's StandardEncoding: the glyph name each code names, empty for the codes it leaves
// unassigned. The endchar operator names its two components by these codes, so this table is the only way to know which
// glyphs it meant.
var standardEncodingNames = [256]string{
	32: "space", 33: "exclam", 34: "quotedbl", 35: "numbersign", 36: "dollar", 37: "percent",
	38: "ampersand", 39: "quoteright", 40: "parenleft", 41: "parenright", 42: "asterisk", 43: "plus",
	44: "comma", 45: "hyphen", 46: "period", 47: "slash", 48: "zero", 49: "one", 50: "two",
	51: "three", 52: "four", 53: "five", 54: "six", 55: "seven", 56: "eight", 57: "nine",
	58: "colon", 59: "semicolon", 60: "less", 61: "equal", 62: "greater", 63: "question", 64: "at",
	65: "A", 66: "B", 67: "C", 68: "D", 69: "E", 70: "F", 71: "G", 72: "H", 73: "I", 74: "J",
	75: "K", 76: "L", 77: "M", 78: "N", 79: "O", 80: "P", 81: "Q", 82: "R", 83: "S", 84: "T",
	85: "U", 86: "V", 87: "W", 88: "X", 89: "Y", 90: "Z", 91: "bracketleft", 92: "backslash",
	93: "bracketright", 94: "asciicircum", 95: "underscore", 96: "quoteleft",
	97: "a", 98: "b", 99: "c", 100: "d", 101: "e", 102: "f", 103: "g", 104: "h", 105: "i", 106: "j",
	107: "k", 108: "l", 109: "m", 110: "n", 111: "o", 112: "p", 113: "q", 114: "r", 115: "s",
	116: "t", 117: "u", 118: "v", 119: "w", 120: "x", 121: "y", 122: "z", 123: "braceleft",
	124: "bar", 125: "braceright", 126: "asciitilde", 161: "exclamdown", 162: "cent",
	163: "sterling", 164: "fraction", 165: "yen", 166: "florin", 167: "section", 168: "currency",
	169: "quotesingle", 170: "quotedblleft", 171: "guillemotleft", 172: "guilsinglleft",
	173: "guilsinglright", 174: "fi", 175: "fl", 177: "endash", 178: "dagger", 179: "daggerdbl",
	180: "periodcentered", 182: "paragraph", 183: "bullet", 184: "quotesinglbase",
	185: "quotedblbase", 186: "quotedblright", 187: "guillemotright", 188: "ellipsis",
	189: "perthousand", 191: "questiondown", 193: "grave", 194: "acute", 195: "circumflex",
	196: "tilde", 197: "macron", 198: "breve", 199: "dotaccent", 200: "dieresis", 202: "ring",
	203: "cedilla", 205: "hungarumlaut", 206: "ogonek", 207: "caron", 208: "emdash", 225: "AE",
	227: "ordfeminine", 232: "Lslash", 233: "Oslash", 234: "OE", 235: "ordmasculine", 241: "ae",
	245: "dotlessi", 248: "lslash", 249: "oslash", 250: "oe", 251: "germandbls",
}
