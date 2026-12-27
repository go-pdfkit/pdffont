// Package pdffont is the PDF side of a font: not the outlines, which are the
// font program's business, but everything the document itself says about how a
// string of bytes is to be read. Which codes a string holds, how wide each one
// is, what each is called, and what text each stands for.
//
// It is what a renderer needs before it can ask a font program for a glyph,
// and all an extractor needs to read a page back as words. Both would
// otherwise have to say the same things twice.
package pdffont

import (
	"errors"
	"sync/atomic"

	"github.com/go-pdfkit/reader"
)

// cidWidthVisits counts the list entries /W arrays made the reader visit, so a
// test can say what a shared list costs (bounded by maxWidthWork per array).
var cidWidthVisits atomic.Int64

// A Kind says how a font's codes are read.
type Kind int

const (
	// Simple fonts take one byte a code and are addressed by glyph name.
	Simple Kind = iota
	// Composite fonts take a character identifier, usually two bytes wide.
	Composite
	// Type3 fonts draw each glyph by running a little content stream.
	Type3
)

// A Font is a font as the document describes it.
type Font struct {
	kind       Kind
	dict       reader.Dict
	descriptor reader.Dict
	doc        *reader.Document

	names map[int]string // what each code is called, for a simple font
	// chosen says which of those names the document chose itself, in a
	// Differences array, rather than inheriting from a base encoding.
	chosen   map[int]bool
	widths   map[int]float64 // in text space: a thousandth of the point size
	runs     []widthRun      // /W runs of a composite font, kept as ranges
	segs     []widthSeg      // runs as disjoint sorted segments, searched by Width
	defaultW float64
	toUni    map[int]string
	symbolic bool
	// std is the standard font named by a simple font that lists no widths.
	std *std14Face

	// err is the first refusal by the document's budget or delivery ceiling of
	// a stream this font decoded. A font whose map was refused reads text the
	// way a font with no map does, which is a wrong answer, not a degraded one:
	// whoever holds the budget must be able to ask.
	err error

	// fallback is a last resort for codes the document itself says nothing
	// about: what the embedded font program calls them. A caller that can
	// read the program installs one.
	fallback func(code int) (string, bool)

	// cidToGID maps a character identifier to a glyph number, for a composite
	// font whose descendant carries a map rather than using them as they are.
	cidToGID []byte

	// The pieces only a Type 3 font has.
	fontMatrix [6]float64
	charProcs  reader.Dict
	t3Res      reader.Dict

	// space keeps what SpaceWidth found.
	space atomic.Pointer[spaceWidth]
}

// Read takes what a font dictionary says. It never fails: a dictionary that
// says nothing useful gives a font that reads its codes one byte at a time and
// advances by half an em, which is what a reader has to do with one anyway.
func Read(d *reader.Document, dict reader.Dict) *Font {
	f := &Font{
		doc: d, dict: dict, widths: map[int]float64{}, defaultW: 0.5,
		fontMatrix: [6]float64{0.001, 0, 0, 0.001, 0, 0},
	}
	switch sub, _ := reader.ToName(f.resolve(dict.Get("Subtype"))); sub {
	case "Type0":
		f.kind = Composite
		f.readComposite()
	case "Type3":
		f.kind = Type3
		f.readType3()
	default:
		f.kind = Simple
		f.readSimple()
	}
	f.toUni = f.readToUnicode()
	return f
}

// Err reports the first refusal, by the document's decode budget or delivery
// ceiling ([reader.ErrOverBudget]), of a stream this font decoded: its
// /ToUnicode map, its CIDToGIDMap or its program. Nil when nothing was refused.
// A stream that is merely damaged is not a refusal and is not reported.
func (f *Font) Err() error { return f.err }

// refused records err when it is a refusal by the budget or the ceiling.
func (f *Font) refused(err error) {
	if f.err == nil && errors.Is(err, reader.ErrOverBudget) {
		f.err = err
	}
}

// HeldBytes is what this font keeps once read, beyond its dictionaries: the
// /ToUnicode map (counted 64 bytes an entry plus its text, which is what a Go
// map of strings costs) and the CIDToGIDMap. A renderer that holds many fonts at
// once charges it to its account; the decodes that made them are charged as
// they happen, through the document's budget, and are not counted twice here.
func (f *Font) HeldBytes() int64 {
	n := int64(len(f.cidToGID)) + f.widthBytes()
	for _, s := range f.toUni {
		n += 64 + int64(len(s))
	}
	return n
}

// Kind says how this font's codes are read.
func (f *Font) Kind() Kind { return f.kind }

// Dict is the font dictionary itself, for whatever a caller needs that this
// does not say.
func (f *Font) Dict() reader.Dict { return f.dict }

// Descriptor is the font descriptor, which is where an embedded program lives.
func (f *Font) Descriptor() reader.Dict { return f.descriptor }

// Symbolic reports a font that says it is addressed through its own character
// map rather than through an encoding of names.
func (f *Font) Symbolic() bool { return f.symbolic }

// FontMatrix is how a Type 3 font's glyph space relates to text space. For
// every other kind it is a thousandth, which is what the format assumes.
func (f *Font) FontMatrix() [6]float64 { return f.fontMatrix }

// CharProcs are a Type 3 font's glyph drawings, by name.
func (f *Font) CharProcs() reader.Dict { return f.charProcs }

// Type3Resources are what a Type 3 font's glyph drawings draw with.
func (f *Font) Type3Resources() reader.Dict { return f.t3Res }

// Codes cuts a string into the codes it holds: one byte at a time for a simple
// font, two for a composite one, which is what every composite encoding seen in
// the wild uses.
func (f *Font) Codes(s []byte) []int {
	if f.kind != Composite {
		out := make([]int, len(s))
		for i, b := range s {
			out[i] = int(b)
		}
		return out
	}
	out := make([]int, 0, len(s)/2)
	for i := 0; i+1 < len(s); i += 2 {
		out = append(out, int(s[i])<<8|int(s[i+1]))
	}
	return out
}

// Width is how far the pen moves for one code, in text space — a multiple of
// the point size, so a width of half means half an em.
//
// A font naming one of the fourteen standard faces and listing no /Widths
// advances by that face's metrics, although [Font.HasWidth] stays false.
func (f *Font) Width(code int) float64 {
	if w, ok := f.widthOf(code); ok {
		return w
	}
	if w, ok := f.standardWidth(code); ok {
		return w
	}
	return f.defaultW
}

// Widths of a composite font are asked for by two-byte codes.
const (
	maxCID        = 1<<16 - 1
	maxWidthRuns  = 1 << 14          // runs of a /W array kept as ranges
	maxWidthWork  = 4 * (maxCID + 1) // list entries one /W array may make the reader visit
	widthEntryB   = 64               // what a map entry of widths costs
	widthRunBytes = 32               // what a kept run costs
)

// widthRun is a /W run `first last w`, kept as the three numbers it is.
type widthRun struct {
	first, last int
	w           float64
}

// widthOf answers for a code: an identifier the document named alone wins over
// a run, and of two runs the later one wins.
func (f *Font) widthOf(code int) (float64, bool) {
	if w, ok := f.widths[code]; ok {
		return w, true
	}
	return lookupWidth(f.segs, code)
}

// widthBytes is what the widths of this font hold.
func (f *Font) widthBytes() int64 {
	return int64(len(f.widths))*widthEntryB + int64(len(f.runs))*widthRunBytes
}

// chargeWidths puts what a /W array kept on the document's account, once, and a
// font whose widths the account refuses keeps none: it then advances by its
// default width, which is what a font with no /W does.
func (f *Font) chargeWidths() {
	// Only the Charge hook is the document's account: Limit bounds one filter's
	// output, not what the fonts hold.
	if !f.charge(f.widthBytes()) {
		f.widths, f.runs = map[int]float64{}, nil
	}
	f.segs = buildWidthIndex(f.runs) // once per font, after the last run is kept
}

// HasWidth reports whether the document said how wide this code is, rather
// than the width being the fallback [Font.Width] gives for one it did not.
//
// It matters for a font the document does not carry. One of the fourteen
// standard faces may be written with no widths at all, and then [Font.Width]
// gives the standard face's own advance: what a viewer is expected to use, but
// not something the document states, and a viewer may draw with a substitute.
// So this stays false, a reader drawing a stand-in takes the stand-in's
// advances, and a caller that must be sure where a glyph is must not be.
func (f *Font) HasWidth(code int) bool {
	_, ok := f.widthOf(code)
	return ok
}

// GlyphName is what the document's encoding calls a code. ok is false for a
// composite font, which names nothing, and for a code the encoding passes over.
func (f *Font) GlyphName(code int) (string, bool) {
	name, ok := f.names[code]
	return name, ok
}

// Text is what a code stands for as characters: what the font's ToUnicode map
// says, or failing that what its glyph name says. ok is false when neither
// does — a subsetted font naming its glyphs g17 and carrying no map cannot be
// read back, and saying so is better than guessing.
func (f *Font) Text(code int) (string, bool) {
	if s, ok := f.toUni[code]; ok && s != "" {
		return s, true
	}
	if name, ok := f.names[code]; ok && f.namedByTheDocument(code) {
		// Not one character: a name may say it is a ligature of several, and
		// a code that stands for two letters has to give back two.
		if text, ok := TextOfGlyphName(name); ok {
			return text, true
		}
	}
	if f.fallback != nil {
		if s, ok := f.fallback(code); ok && s != "" {
			return s, true
		}
	}
	return "", false
}

// SetFallback installs a last resort for codes the document says nothing
// about: what the embedded font program calls them.
//
// A font that says it is symbolic is addressed through its own character map,
// and what that map says is the only honest answer for a code the document did
// not name. Reading the program is another package's work, so a caller that
// can do it hands the answer in here.
func (f *Font) SetFallback(fn func(code int) (string, bool)) {
	f.fallback = fn
	f.space.Store(nil) // a code it names may be the space
}

// namedByTheDocument reports whether a code's name can be believed as a
// statement about which character it is.
//
// A font that says it is symbolic is addressed through its own character map,
// and the base encoding is then a guess. It is a bad one: a mathematical font
// puts a capital gamma where the standard encoding puts an inverted
// exclamation mark, and reading the name would give the wrong letter with
// nothing to say so. A name the document chose itself, in a Differences
// array, is a different matter — that one it meant.
func (f *Font) namedByTheDocument(code int) bool {
	return !f.symbolic || f.chosen[code]
}

// Chosen reports whether the document named this code itself rather than
// inheriting the name from a base encoding.
func (f *Font) Chosen(code int) bool { return f.chosen[code] }

// CIDToGID maps a character identifier to a glyph number for a composite font.
// ok is false when the font's map does not reach that far.
func (f *Font) CIDToGID(cid int) (int, bool) {
	if f.cidToGID == nil {
		return cid, true
	}
	// Compared as a count of pairs: cid*2 overflows a 32-bit int and a negative
	// identifier is a panic, both for a code the caller did not check.
	if cid < 0 || cid >= len(f.cidToGID)/2 {
		return 0, false
	}
	i := cid * 2
	return int(f.cidToGID[i])<<8 | int(f.cidToGID[i+1]), true
}

// Program is the embedded font program: which key it arrived under, and its
// bytes. ok is false for a font whose program is not embedded, which is every
// standard face and many others besides.
func (f *Font) Program() (reader.Name, []byte, bool) {
	for _, key := range []reader.Name{"FontFile2", "FontFile3", "FontFile"} {
		stream, ok := reader.ToStream(f.resolve(f.descriptor.Get(key)))
		if !ok {
			continue
		}
		data, img, err := f.doc.DecodeStream(stream)
		if err != nil || img != "" {
			f.refused(err)
			continue
		}
		return key, data, true
	}
	return "", nil, false
}

// floatOf reads a number, or gives a default.
func floatOf(o reader.Object, def float64) float64 {
	if v, ok := reader.ToFloat(o); ok {
		return v
	}
	return def
}
