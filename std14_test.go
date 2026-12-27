package pdffont

import (
	"testing"

	"github.com/go-pdfkit/reader"
)

// bareFont is a simple font that lists no widths.
func bareFont(t *testing.T, subtype, base string, extra reader.Dict) *Font {
	t.Helper()
	return fontDoc(t, func(w *reader.Writer) reader.Dict {
		d := reader.Dict{"Type": reader.Name("Font"), "Subtype": reader.Name(subtype), "BaseFont": reader.Name(base)}
		for k, v := range extra {
			d[reader.Name(k)] = v
		}
		return d
	})
}

// The expected figures are those of the AFM files, over a thousand.
func TestStandardWidthsOfAFontThatListsNone(t *testing.T) {
	differences := reader.Dict{"Encoding": reader.Dict{
		"Differences": reader.Array{reader.Integer(65), reader.Name("m"), reader.Name("g12")}}}
	winAnsi := reader.Dict{"Encoding": reader.Name("WinAnsiEncoding")}
	for _, c := range []struct {
		base  string
		extra reader.Dict
		code  int
		want  float64
	}{
		{"Times-Roman", nil, 'a', 0.444},
		{"Times-Roman", nil, ' ', 0.25},
		{"Times-Roman", nil, 'D', 0.722},
		{"Times-Bold", nil, 'a', 0.5},
		{"Times-Italic", nil, 'D', 0.722},
		{"Times-BoldItalic", nil, 'd', 0.5},
		{"Helvetica", nil, 'i', 0.222},
		{"Helvetica-Oblique", nil, 'i', 0.222},
		{"Helvetica-Bold", nil, 'i', 0.278},
		{"Helvetica-BoldOblique", nil, 'W', 0.944},
		{"Courier-Bold", nil, 'i', 0.6},
		{"ArialMT", nil, 'i', 0.222},
		{"Arial,Bold", nil, 'i', 0.278},
		{"Arial, Italic", nil, 'i', 0.222}, // spaces do not count
		{"CourierNewPSMT", nil, 'i', 0.6},
		{"TimesNewRomanPSMT", nil, 'a', 0.444},
		{"TimesNewRoman,Bold", nil, 'a', 0.5},
		{"TimesNewRoman-Italic", nil, 'a', 0.5},
		{"TimesNewRomanPS-BoldItalicMT", nil, 'd', 0.5},
		// The quote of the standard encoding, and of WinAnsi.
		{"Times-Roman", nil, '\'', 0.333},
		{"Times-Roman", winAnsi, '\'', 0.18},
		{"Times-Roman", winAnsi, 0x97, 1}, // emdash
		// What the document names wins; a name the face has no glyph for, and
		// a code with no name, keep the fallback.
		{"Times-Roman", differences, 'A', 0.778},
		{"Times-Roman", differences, 'B', 0.5},
		{"Times-Roman", nil, 1, 0.5},
		// Code 32 is a space when its name says nothing.
		{"Times-Roman", reader.Dict{"Encoding": reader.Dict{
			"Differences": reader.Array{reader.Integer(32), reader.Name("g3")}}}, ' ', 0.25},
		// Symbol and ZapfDingbats have encodings of their own.
		{"Symbol", nil, 'a', 0.631}, // alpha
		{"SymbolMT", nil, ' ', 0.25},
		{"Symbol", winAnsi, 'a', 0.5},     // a named encoding chooses the name, and Symbol has no "a"
		{"Symbol", differences, 'A', 0.5}, // Symbol has no "m"
		{"Symbol", reader.Dict{"Encoding": reader.Dict{
			"Differences": reader.Array{reader.Integer(65), reader.Name("alpha")}}}, 'A', 0.631},
		{"Symbol", nil, 1, 0.5},
		{"ZapfDingbats", nil, '!', 0.974},
		// Not one of them: a subset tag is not stripped, nor a name guessed.
		{"ABCDEF+Times-Roman", nil, 'a', 0.5},
		{"Verdana", nil, 'a', 0.5},
	} {
		f := bareFont(t, "Type1", c.base, c.extra)
		if got := f.Width(c.code); got != c.want {
			t.Errorf("%s code %d: width %v, want %v", c.base, c.code, got, c.want)
		}
		// It is not something the document stated.
		if f.HasWidth(c.code) {
			t.Errorf("%s code %d: HasWidth", c.base, c.code)
		}
	}
}

func TestStandardWidthsAreOnlyForSimpleFontsWithNoWidths(t *testing.T) {
	if got := bareFont(t, "TrueType", "Arial", nil).Width('i'); got != 0.222 {
		t.Errorf("a TrueType Arial: %v", got)
	}
	if got := bareFont(t, "Type3", "Helvetica", nil).Width('i'); got == 0.222 {
		t.Error("a Type 3 font took Helvetica's width")
	}
	// A /Widths array speaks for itself, also for a code it leaves out.
	f := bareFont(t, "Type1", "Helvetica", reader.Dict{"FirstChar": reader.Integer(65), "Widths": widthArray(600)})
	if got := f.Width('i'); got != 0.5 {
		t.Errorf("outside /Widths: %v", got)
	}
	for _, f := range []*Font{bareFont(t, "Type1", "Times-Roman", nil), bareFont(t, "Type1", "Symbol", nil)} {
		for _, code := range []int{-1, 256} {
			if got := f.Width(code); got != 0.5 {
				t.Errorf("code %d: %v", code, got)
			}
		}
	}
}

// Every name accepted stands for its own face.
func TestStandardNames(t *testing.T) {
	for face, names := range map[*std14Face][]string{
		&faceCourier: {"Courier", "Courier-Oblique", "Courier-Bold", "Courier-BoldOblique",
			"Courier,Italic", "Courier,Bold", "Courier,BoldItalic",
			"CourierNew", "CourierNew,Italic", "CourierNew,Bold", "CourierNew,BoldItalic",
			"CourierNew-Italic", "CourierNew-Bold", "CourierNew-BoldItalic",
			"CourierNewPSMT", "CourierNewPS-ItalicMT", "CourierNewPS-BoldMT", "CourierNewPS-BoldItalicMT"},
		&faceHelvetica: {"Helvetica", "Helvetica-Oblique", "Helvetica,Italic", "Helvetica-Italic",
			"Arial", "Arial,Italic", "Arial-Italic", "Arial-ItalicMT", "ArialMT"},
		&faceHelveticaBold: {"Helvetica-Bold", "Helvetica-BoldOblique", "Helvetica,Bold", "Helvetica,BoldItalic",
			"Helvetica-BoldItalic", "Arial,Bold", "Arial,BoldItalic", "Arial-Bold", "Arial-BoldItalic",
			"Arial-BoldMT", "Arial-BoldItalicMT"},
		&faceTimesRoman: {"Times-Roman", "TimesNewRoman", "TimesNewRomanPS", "TimesNewRomanPSMT"},
		&faceTimesBold: {"Times-Bold", "TimesNewRoman,Bold", "TimesNewRoman-Bold", "TimesNewRomanPS-Bold",
			"TimesNewRomanPS-BoldMT", "TimesNewRomanPSMT,Bold"},
		&faceTimesItalic: {"Times-Italic", "TimesNewRoman,Italic", "TimesNewRoman-Italic", "TimesNewRomanPS-Italic",
			"TimesNewRomanPS-ItalicMT", "TimesNewRomanPSMT,Italic"},
		&faceTimesBoldItalic: {"Times-BoldItalic", "TimesNewRoman,BoldItalic", "TimesNewRoman-BoldItalic",
			"TimesNewRomanPS-BoldItalic", "TimesNewRomanPS-BoldItalicMT", "TimesNewRomanPSMT,BoldItalic"},
		&faceSymbol: {"Symbol", "Symbol,Italic", "Symbol,Bold", "Symbol,BoldItalic",
			"SymbolMT", "SymbolMT,Italic", "SymbolMT,Bold", "SymbolMT,BoldItalic"},
		&faceZapfDingbats: {"ZapfDingbats"},
	} {
		for _, name := range names {
			if std14FaceOf(name) != face {
				t.Errorf("%s: not its face", name)
			}
		}
	}
}

func TestStandardWidth(t *testing.T) {
	for _, c := range []struct {
		base, glyph string
		want        float64
		ok          bool
	}{
		{"Helvetica", "quotesingle", 0.191, true},
		{"Courier", "Aacute", 0.6, true},
		{"Courier", "alpha", 0, false},
		{"Symbol", "apple", 0.79, true}, // unencoded, reached by name
		{"Times-Roman", "", 0, false},
		{"Verdana", "a", 0, false},
	} {
		if got, ok := StandardWidth(c.base, c.glyph); got != c.want || ok != c.ok {
			t.Errorf("StandardWidth(%q, %q) = %v, %v", c.base, c.glyph, got, ok)
		}
	}
}
