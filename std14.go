package pdffont

import (
	"slices"
	"strings"

	"github.com/go-pdfkit/reader"
)

// The fourteen standard fonts (ISO 32000-1 9.6.2.2) may be named with no
// /Widths at all (Table 111): every reader is expected to have their metrics.
// The metrics are Adobe's Core 14 AFM files, kept unmodified in testdata/std14
// with their licence; std14_tables.go is made from them.

// std14Face is what one of the fourteen says about its glyphs.
type std14Face struct {
	names  []string     // glyph names, sorted
	widths []uint16     // in thousandths, one per name; nil when all are fixed
	fixed  uint16       // the width of every glyph of a fixed-pitch face
	codes  *[256]uint16 // Symbol and ZapfDingbats: the width per built-in code
}

var (
	faceCourier         = std14Face{names: std14LatinNames[:], fixed: 600}
	faceHelvetica       = std14Face{names: std14LatinNames[:], widths: std14Helvetica[:]}
	faceHelveticaBold   = std14Face{names: std14LatinNames[:], widths: std14HelveticaBold[:]}
	faceTimesRoman      = std14Face{names: std14LatinNames[:], widths: std14TimesRoman[:]}
	faceTimesBold       = std14Face{names: std14LatinNames[:], widths: std14TimesBold[:]}
	faceTimesItalic     = std14Face{names: std14LatinNames[:], widths: std14TimesItalic[:]}
	faceTimesBoldItalic = std14Face{names: std14LatinNames[:], widths: std14TimesBoldItalic[:]}
	faceSymbol          = std14Face{names: std14SymbolNames[:], widths: std14Symbol[:], codes: &std14SymbolCodes}
	faceZapfDingbats    = std14Face{names: std14ZapfDingbatsNames[:], widths: std14ZapfDingbats[:], codes: &std14ZapfDingbatsCodes}
)

// std14FaceOf is the face a /BaseFont stands for, or nil. The names accepted,
// beyond the fourteen, are those of poppler's base14FontMap (GfxFont.cc), and as
// there spaces are ignored and a subset tag is not.
func std14FaceOf(baseFont string) *std14Face {
	switch strings.ReplaceAll(baseFont, " ", "") {
	case "Courier", "Courier-Oblique", "Courier-Bold", "Courier-BoldOblique",
		"Courier,Italic", "Courier,Bold", "Courier,BoldItalic",
		"CourierNew", "CourierNew,Italic", "CourierNew,Bold", "CourierNew,BoldItalic",
		"CourierNew-Italic", "CourierNew-Bold", "CourierNew-BoldItalic",
		"CourierNewPSMT", "CourierNewPS-ItalicMT", "CourierNewPS-BoldMT", "CourierNewPS-BoldItalicMT":
		return &faceCourier
	case "Helvetica", "Helvetica-Oblique", "Helvetica,Italic", "Helvetica-Italic",
		"Arial", "Arial,Italic", "Arial-Italic", "Arial-ItalicMT", "ArialMT":
		return &faceHelvetica
	case "Helvetica-Bold", "Helvetica-BoldOblique", "Helvetica,Bold", "Helvetica,BoldItalic", "Helvetica-BoldItalic",
		"Arial,Bold", "Arial,BoldItalic", "Arial-Bold", "Arial-BoldItalic", "Arial-BoldMT", "Arial-BoldItalicMT":
		return &faceHelveticaBold
	case "Times-Roman", "TimesNewRoman", "TimesNewRomanPS", "TimesNewRomanPSMT":
		return &faceTimesRoman
	case "Times-Bold", "TimesNewRoman,Bold", "TimesNewRoman-Bold", "TimesNewRomanPS-Bold",
		"TimesNewRomanPS-BoldMT", "TimesNewRomanPSMT,Bold":
		return &faceTimesBold
	case "Times-Italic", "TimesNewRoman,Italic", "TimesNewRoman-Italic", "TimesNewRomanPS-Italic",
		"TimesNewRomanPS-ItalicMT", "TimesNewRomanPSMT,Italic":
		return &faceTimesItalic
	case "Times-BoldItalic", "TimesNewRoman,BoldItalic", "TimesNewRoman-BoldItalic", "TimesNewRomanPS-BoldItalic",
		"TimesNewRomanPS-BoldItalicMT", "TimesNewRomanPSMT,BoldItalic":
		return &faceTimesBoldItalic
	case "Symbol", "Symbol,Italic", "Symbol,Bold", "Symbol,BoldItalic",
		"SymbolMT", "SymbolMT,Italic", "SymbolMT,Bold", "SymbolMT,BoldItalic":
		return &faceSymbol
	case "ZapfDingbats":
		return &faceZapfDingbats
	}
	return nil
}

// width is how wide a face draws the glyph of this name, in thousandths.
func (s *std14Face) width(name string) (uint16, bool) {
	i, ok := slices.BinarySearch(s.names, name)
	if !ok {
		return 0, false
	}
	if s.widths == nil {
		return s.fixed, true
	}
	return s.widths[i], true
}

// StandardWidth is how wide the standard font a /BaseFont stands for draws the
// glyph of this name, in text space (a multiple of the point size). ok is false
// when the name stands for none of the fourteen, or the face has no such glyph.
func StandardWidth(baseFont, glyph string) (float64, bool) {
	s := std14FaceOf(baseFont)
	if s == nil {
		return 0, false
	}
	w, ok := s.width(glyph)
	return float64(w) / 1000, ok
}

// readStandard remembers the standard face of a font that lists no widths.
func (f *Font) readStandard() {
	if _, ok := reader.ToArray(f.resolve(f.dict.Get("Widths"))); ok {
		return
	}
	name, _ := reader.ToName(f.resolve(f.dict.Get("BaseFont")))
	f.std = std14FaceOf(string(name))
}

// standardWidth is the advance of a code in the standard face the font names,
// for a font that lists none. As poppler does, the glyph is found by the name
// the encoding gives the code, and code 32 is a space when nothing else says
// how wide it is. Symbol and ZapfDingbats have encodings of their own (Annex
// D), which hold for every code the document did not name itself.
func (f *Font) standardWidth(code int) (float64, bool) {
	s := f.std
	if s == nil {
		return 0, false
	}
	if s.codes != nil && !f.chosen[code] {
		if code < 0 || code >= len(s.codes) || s.codes[code] == 0 {
			return 0, false
		}
		return float64(s.codes[code]) / 1000, true
	}
	w, ok := s.width(f.names[code])
	if !ok && code == ' ' {
		w, ok = s.width("space")
	}
	return float64(w) / 1000, ok
}
