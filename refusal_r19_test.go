package pdffont

import (
	"bytes"
	"errors"
	"testing"

	"github.com/go-pdfkit/reader"
)

// A stream the document's budget or ceiling refused is not a stream that said
// nothing: the font keeps it in Err, so a walk can end with an error instead of
// reading "A" where the map said "Z".
func TestAFontSaysWhichStreamTheBudgetRefused(t *testing.T) {
	pad := bytes.Repeat([]byte("% pad\n"), 4096)
	cmap := append([]byte("beginbfchar <41> <005A> endbfchar\n"), pad...)
	builds := map[string]func(w *reader.Writer) reader.Dict{
		"ToUnicode": func(w *reader.Writer) reader.Dict {
			return reader.Dict{"Subtype": reader.Name("Type1"), "ToUnicode": flateStream(w, cmap)}
		},
		"CIDToGIDMap": func(w *reader.Writer) reader.Dict {
			kid := reader.Dict{"Subtype": reader.Name("CIDFontType2"),
				"CIDToGIDMap": flateStream(w, make([]byte, 64<<10))}
			return reader.Dict{"Subtype": reader.Name("Type0"), "DescendantFonts": reader.Array{w.Add(kid)}}
		},
		"program": func(w *reader.Writer) reader.Dict {
			return reader.Dict{"Subtype": reader.Name("TrueType"),
				"FontDescriptor": w.Add(reader.Dict{"Type": reader.Name("FontDescriptor"),
					"FontFile2": flateStream(w, make([]byte, 64<<10))})}
		},
	}
	for name, build := range builds {
		d, dict := fontIn(t, build)
		d.SetDecodeBudget(reader.DecodeBudget{Limit: 4096})
		f := Read(d, dict)
		f.Program()
		if err := f.Err(); !errors.Is(err, reader.ErrOverBudget) {
			t.Errorf("%s: refused by the limit, Err() = %v", name, err)
		}
		// The same font under the shipped budget is read, and says nothing.
		d, dict = fontIn(t, build)
		f = Read(d, dict)
		f.Program()
		if err := f.Err(); err != nil {
			t.Errorf("%s: nothing was refused, Err() = %v", name, err)
		}
	}
}

// A map that is damaged, or an image, is not a refusal: Err stays nil.
func TestAFontWhoseMapIsDamagedHasNoRefusal(t *testing.T) {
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
		if err := f.Err(); err != nil {
			t.Errorf("%s: a damaged map is not a refusal: %v", name, err)
		}
	}
}

// refused keeps the first refusal and ignores every other error.
func TestAFontKeepsTheFirstRefusalOnly(t *testing.T) {
	f := &Font{}
	f.refused(errors.New("not a refusal"))
	if f.Err() != nil {
		t.Fatalf("a plain error was kept: %v", f.Err())
	}
	first := errors.Join(reader.ErrOverBudget, errors.New("first"))
	f.refused(first)
	f.refused(errors.Join(reader.ErrOverBudget, errors.New("second")))
	if f.Err() != first {
		t.Fatalf("the first refusal was replaced: %v", f.Err())
	}
}
