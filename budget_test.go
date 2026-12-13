package pdffont

import (
	"bytes"
	"compress/zlib"
	"testing"

	"github.com/go-pdfkit/reader"
)

func deflated(payload []byte) []byte {
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	w.Write(payload)
	w.Close()
	return b.Bytes()
}

func flateStream(w *reader.Writer, payload []byte) reader.Object {
	return w.Add(&reader.Stream{Dict: reader.Dict{"Filter": reader.Name("FlateDecode")}, Raw: deflated(payload)})
}

// charged counts the bytes the document's filters report through its hook.
type charged struct{ total int64 }

func (c *charged) charge(n int64) error { c.total += n; return nil }

// A /ToUnicode map is read under the document's hook AND under its own ceiling:
// a map that inflates past maxCMapBytes is refused while it inflates, so the
// hook never sees more than the ceiling plus one 32 KiB chunk, and no token is
// ever built from it.
func TestAToUnicodeBombIsRefusedWhileItInflates(t *testing.T) {
	bomb := append([]byte("beginbfchar <41> <03B1> endbfchar"), bytes.Repeat([]byte(" "), 64<<20)...)
	d, dict := fontIn(t, func(w *reader.Writer) reader.Dict {
		return reader.Dict{"Subtype": reader.Name("Type1"), "ToUnicode": flateStream(w, bomb)}
	})
	var c charged
	d.SetDecodeBudget(reader.DecodeBudget{Charge: c.charge})
	f := Read(d, dict)
	if s, ok := f.Text('A'); !ok || s != "A" {
		t.Fatalf("a refused map must leave the encoding to answer: %q (%v)", s, ok)
	}
	if c.total == 0 || c.total > maxCMapBytes+(64<<10) {
		t.Fatalf("hook saw %d bytes, want 0 < n <= %d", c.total, maxCMapBytes+(64<<10))
	}
}

// A map under the ceiling is still read, through the document's hook.
func TestAToUnicodeUnderTheCeilingIsReadAndCharged(t *testing.T) {
	cmap := []byte("beginbfchar <41> <03B1> endbfchar")
	d, dict := fontIn(t, func(w *reader.Writer) reader.Dict {
		return reader.Dict{"Subtype": reader.Name("Type1"), "ToUnicode": flateStream(w, cmap)}
	})
	var c charged
	d.SetDecodeBudget(reader.DecodeBudget{Charge: c.charge})
	if s, ok := Read(d, dict).Text('A'); !ok || s != "α" {
		t.Fatalf("Text('A') = %q (%v)", s, ok)
	}
	// The reader now also charges the lexer's bytes of the objects it parsed to
	// build the font, so the hook sees at least the decoded map, never less.
	if c.total < int64(len(cmap)) {
		t.Fatalf("charged %d, want at least %d", c.total, len(cmap))
	}
}

// The embedded program is decoded under the document's budget: its limit
// refuses it, and its bytes reach the hook.
func TestAFontProgramIsDecodedUnderTheDocumentBudget(t *testing.T) {
	program := make([]byte, 100<<10)
	build := func(w *reader.Writer) reader.Dict {
		return reader.Dict{"Subtype": reader.Name("TrueType"),
			"FontDescriptor": w.Add(reader.Dict{"Type": reader.Name("FontDescriptor"),
				"FontFile2": flateStream(w, program)})}
	}
	d, dict := fontIn(t, build)
	var c charged
	d.SetDecodeBudget(reader.DecodeBudget{Charge: c.charge})
	if _, data, ok := Read(d, dict).Program(); !ok || len(data) != len(program) || c.total < int64(len(program)) {
		t.Fatalf("program: ok %v, %d bytes, charged %d", ok, len(data), c.total)
	}
	d, dict = fontIn(t, build)
	d.SetDecodeBudget(reader.DecodeBudget{Limit: 4096})
	if _, _, ok := Read(d, dict).Program(); ok {
		t.Fatal("a program past the document's limit was handed over")
	}
}

// A map the filters could not hand over whole is not read from what they did
// hand over: an image filter's raw bytes and a flate stream cut short both
// carry a valid-looking map, and neither may answer for the font.
func TestAToUnicodeMapThatDidNotDecodeWholeSaysNothing(t *testing.T) {
	cmap := []byte("beginbfchar <41> <03B1> endbfchar")
	cut := deflated(append(cmap, bytes.Repeat([]byte("% pad\n"), 4096)...))
	cut = cut[:len(cut)/2]
	for name, st := range map[string]*reader.Stream{
		"image filter": {Dict: reader.Dict{"Filter": reader.Name("DCTDecode")}, Raw: cmap},
		"cut flate":    {Dict: reader.Dict{"Filter": reader.Name("FlateDecode")}, Raw: cut},
	} {
		f := fontDoc(t, func(w *reader.Writer) reader.Dict {
			return reader.Dict{"Subtype": reader.Name("Type1"), "ToUnicode": w.Add(st)}
		})
		if s, ok := f.Text('A'); !ok || s != "A" {
			t.Errorf("%s: the map answered for the font: %q (%v)", name, s, ok)
		}
	}
}

// A map is cut into at most maxCMapTokens tokens, whatever its size.
func TestACMapIsCutIntoABoundedNumberOfTokens(t *testing.T) {
	toks, ok := cmapTokens(bytes.Repeat([]byte("<>"), maxCMapBytes/2), nil)
	if !ok || len(toks) != maxCMapTokens {
		t.Fatalf("%d tokens, want exactly the cap %d", len(toks), maxCMapTokens)
	}
}

// HeldBytes counts what a read font keeps: each ToUnicode entry at 64 bytes and
// its text, and the whole CIDToGIDMap.
func TestAFontSaysWhatItHolds(t *testing.T) {
	f := fontDoc(t, func(w *reader.Writer) reader.Dict {
		return reader.Dict{"Subtype": reader.Name("Type1"),
			"ToUnicode": w.Add(&reader.Stream{Dict: reader.Dict{},
				Raw: []byte("beginbfchar <41> <0061> <42> <0062> endbfchar")})}
	})
	if got := f.HeldBytes(); got != 2*(64+1) {
		t.Errorf("HeldBytes() = %d, want %d", got, 2*(64+1))
	}
	f.cidToGID = make([]byte, 1000)
	if got := f.HeldBytes(); got != 1000+2*(64+1) {
		t.Errorf("with a CIDToGIDMap: %d", got)
	}
}
