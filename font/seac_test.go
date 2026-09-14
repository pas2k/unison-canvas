// Copyright (c) 2026 by Richard A. Wilkes. All rights reserved.
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, version 2.0. If a copy of the MPL was not distributed with
// this file, You can obtain one at http://mozilla.org/MPL/2.0/.
//
// This Source Code Form is "Incompatible With Secondary Licenses", as
// defined by the Mozilla Public License, version 2.0.

package font

import (
	"testing"

	tsfont "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
)

// TestSeacGlyphComposes is the whole point: a CFF glyph drawn as "that glyph with this accent over it" has to come back
// with an outline and a box, because what the font hands over for one directly is nothing at all.
//
// testdata/seac.otf is built by the script beside it; edieresis is composed and ecaron is an ordinary outline, so the
// same font answers for both the behavior and its absence.
func TestSeacGlyphComposes(t *testing.T) {
	tf, err := NewTypefaceFromFile("testdata/seac.otf", 0)
	if err != nil {
		t.Fatal(err)
	}
	gid := func(r rune) opentype.GID { return opentype.GID(tf.UnicharToGlyph(r)) }
	segments := func(r rune) int {
		out, ok := tf.faceGlyphOutline(gid(r))
		if !ok {
			t.Fatalf("U+%04X: no outline", r)
		}
		return len(out.Segments)
	}

	// What the font itself gives for the composed glyph, which is what this exists to make up for.
	bare, _ := tf.face.GlyphDataOutline(gid('ë'))
	if len(bare.Segments) != 0 {
		t.Fatalf("the fixture's composed glyph is expected to have no outline of its own, got %d segments",
			len(bare.Segments))
	}

	base, accent := segments('e'), segments('¨')
	if got := segments('ë'); got != base+accent {
		t.Errorf("composed glyph has %d segments, want %d (%d base + %d accent)", got, base+accent, base, accent)
	}
	// A glyph with an outline of its own is left alone.
	if got := segments('ě'); got != base {
		t.Errorf("the uncomposed control has %d segments, want %d", got, base)
	}
}

// TestSeacGlyphMeasures checks the other half of the wiring. An empty box zaps a glyph before it is ever rasterized, so
// a composed glyph that measured as nothing would still have drawn as nothing however good its outline was.
func TestSeacGlyphMeasures(t *testing.T) {
	tf, err := NewTypefaceFromFile("testdata/seac.otf", 0)
	if err != nil {
		t.Fatal(err)
	}
	ext, ok := tf.faceGlyphExtents(opentype.GID(tf.UnicharToGlyph('ë')))
	if !ok {
		t.Fatal("no extents for the composed glyph")
	}
	// The union of a 400x400 box at (100, 0) and two 100x100 boxes at y=700, in go-text's y-up convention.
	want := tsfont.GlyphExtents{XBearing: 100, YBearing: 800, Width: 400, Height: -800}
	if ext != want {
		t.Errorf("extents = %+v, want %+v", ext, want)
	}
}

// TestSeacAccentIsDisplaced checks that adx and ady are applied. The fixture's eacute puts the same accent 150 right
// and 250 down, so a composition that ignored them would be indistinguishable from edieresis.
func TestSeacAccentIsDisplaced(t *testing.T) {
	tf, err := NewTypefaceFromFile("testdata/seac.otf", 0)
	if err != nil {
		t.Fatal(err)
	}
	ext, ok := tf.faceGlyphExtents(opentype.GID(tf.UnicharToGlyph('é')))
	if !ok {
		t.Fatal("no extents for the displaced glyph")
	}
	want := tsfont.GlyphExtents{XBearing: 100, YBearing: 550, Width: 500, Height: -550}
	if ext != want {
		t.Errorf("extents = %+v, want %+v", ext, want)
	}
}

// TestComposeSeacLeavesItsSourcesAlone is the aliasing check. Both outlines belong to the face's own glyph data, and
// translating one in place would move that accent for every glyph that borrows it and again on every draw.
func TestComposeSeacLeavesItsSourcesAlone(t *testing.T) {
	seg := func(x, y float32) opentype.Segment {
		s := opentype.Segment{Op: opentype.SegmentOpLineTo}
		s.Args[0] = opentype.SegmentPoint{X: x, Y: y}
		return s
	}
	base := tsfont.GlyphOutline{Segments: []opentype.Segment{seg(1, 2)}}
	accent := tsfont.GlyphOutline{Segments: []opentype.Segment{seg(10, 20)}}

	out := composeSeac(base, accent, 5, -7)
	if len(out.Segments) != 2 {
		t.Fatalf("composed %d segments, want 2", len(out.Segments))
	}
	if got := out.Segments[0].Args[0]; got.X != 1 || got.Y != 2 {
		t.Errorf("base moved to %+v", got)
	}
	if got := out.Segments[1].Args[0]; got.X != 15 || got.Y != 13 {
		t.Errorf("accent at %+v, want {15 13}", got)
	}
	if got := accent.Segments[0].Args[0]; got.X != 10 || got.Y != 20 {
		t.Errorf("the source accent was modified: %+v", got)
	}
}

// TestDecodeSeac covers the recognizer, which has to be certain: it runs over every glyph of every CFF font that draws
// nothing, and a false positive would replace a deliberately blank glyph -- a space -- with somebody else's outline.
func TestDecodeSeac(t *testing.T) {
	for _, tc := range []struct {
		name string
		cs   []byte
		want seac
		ok   bool
	}{
		// 0 0 101 200 endchar, the form PragmataPro builds its Cyrillic io with.
		{
			name: "four arguments", cs: []byte{0x8b, 0x8b, 0xf0, 0xf7, 0x5c, 0x0e},
			want: seac{bchar: 101, achar: 200}, ok: true,
		},
		// The same with a leading width, which the operator allows.
		{
			name: "with a width", cs: []byte{0xfa, 0x00, 0x8b, 0x8b, 0xf0, 0xf7, 0x5c, 0x0e},
			want: seac{bchar: 101, achar: 200}, ok: true,
		},
		// 28 is a 16-bit operand: adx = 300, ady = -300.
		{
			name: "16-bit operands", cs: []byte{28, 0x01, 0x2c, 28, 0xfe, 0xd4, 0xf0, 0xf7, 0x5c, 0x0e},
			want: seac{adx: 300, ady: -300, bchar: 101, achar: 200}, ok: true,
		},
		{
			name: "negative small operand", cs: []byte{0xfb, 0x00, 0x8b, 0xf0, 0xf7, 0x5c, 0x0e},
			want: seac{adx: -108, bchar: 101, achar: 200}, ok: true,
		},

		{name: "an empty charstring", cs: nil},
		{name: "a bare endchar", cs: []byte{0x0e}},
		{name: "a width and endchar, which is a space", cs: []byte{0xfa, 0x00, 0x0e}},
		{name: "too few arguments", cs: []byte{0x8b, 0xf0, 0xf7, 0x5c, 0x0e}},
		{name: "too many arguments", cs: []byte{0x8b, 0x8b, 0x8b, 0x8b, 0xf0, 0xf7, 0x5c, 0x0e}},
		// A glyph that draws: rmoveto (21) then the operands and endchar.
		{name: "a glyph that draws", cs: []byte{0x8b, 0x8b, 21, 0x8b, 0x8b, 0xf0, 0xf7, 0x5c, 0x0e}},
		// A subroutine call could put anything on the stack, so the operands are no longer literal.
		{name: "a subroutine call", cs: []byte{0x8b, 10, 0x8b, 0x8b, 0xf0, 0xf7, 0x5c, 0x0e}},
		{name: "a two-byte operator", cs: []byte{0x8b, 0x8b, 12, 35, 0x8b, 0x8b, 0xf0, 0xf7, 0x5c, 0x0e}},
		{name: "bytes after the endchar", cs: []byte{0x8b, 0x8b, 0xf0, 0xf7, 0x5c, 0x0e, 0x8b}},
		{name: "a truncated 16-bit operand", cs: []byte{0x8b, 0x8b, 0xf0, 28, 0x01}},
		{name: "a character code out of range", cs: []byte{0x8b, 0x8b, 28, 0x02, 0x00, 0xf7, 0x5c, 0x0e}},
		{name: "a negative character code", cs: []byte{0x8b, 0x8b, 0xfb, 0x00, 0xf7, 0x5c, 0x0e}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := decodeSeac(tc.cs)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (got %+v)", ok, tc.ok, got)
			}
			if ok && got != tc.want {
				t.Errorf("= %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestStandardEncodingNames spot-checks the table the operator names its components through. The two entries the
// Cyrillic io needs are the ones worth stating outright; the rest is bulk data.
func TestStandardEncodingNames(t *testing.T) {
	for _, tc := range []struct {
		want string
		code byte
	}{
		{"e", 101},
		{"dieresis", 200},
		{"A", 65},
		{"space", 32},
		{"acute", 194},
		{"", 0},   // unassigned
		{"", 127}, // unassigned
		{"", 255}, // unassigned
	} {
		if got := standardEncodingNames[tc.code]; got != tc.want {
			t.Errorf("code %d = %q, want %q", tc.code, got, tc.want)
		}
	}
}
