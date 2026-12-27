package pdffont

import "math"

// A spaceWidth is what [Font.SpaceWidth] found, kept so that a font is searched
// once however many strings it draws.
type spaceWidth struct {
	width  float64
	stated bool
}

// SpaceWidth is how wide this font's space is, in text space, and whether the
// document says so.
//
// The space is the code that reads as U+0020, which is not always code 32: a
// composite font's codes are character identifiers, and code 32 there is
// whatever glyph happens to carry that number. It has to have a width of its
// own that is more than nothing. A width that is only the font's fallback (a
// /DW, a /MissingWidth, the half em of a font that lists no widths) is the
// width of no particular glyph, and a font that never draws a space leaves
// exactly that behind.
//
// The answer is worked out at the first call and kept.
func (f *Font) SpaceWidth() (float64, bool) {
	s := f.space.Load()
	if s == nil {
		s = f.findSpace()
		f.space.Store(s)
	}
	return s.width, s.stated
}

// findSpace looks for the lowest code that reads as a space and has a width.
// A composite font says which of its codes is a space only in its /ToUnicode
// map; the other fonts have 256 codes to ask.
func (f *Font) findSpace() *spaceWidth {
	found := &spaceWidth{}
	lowest := 0
	consider := func(code int, text string) {
		w, ok := f.widthOf(code)
		if TrimText(text) != " " || !ok || w <= 0 {
			return
		}
		// A file can state a number that overflows, and no gap is measured
		// against that.
		if math.IsNaN(w) || math.IsInf(w, 0) {
			return
		}
		if !found.stated || code < lowest {
			lowest, found.width, found.stated = code, w, true
		}
	}
	if f.kind == Composite {
		for code, text := range f.toUni {
			consider(code, text)
		}
		return found
	}
	for code := 0; code < 256; code++ {
		text, _ := f.Text(code)
		consider(code, text)
	}
	return found
}
