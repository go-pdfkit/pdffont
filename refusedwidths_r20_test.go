package pdffont

import (
	"bytes"
	"errors"
	"testing"

	"github.com/go-pdfkit/reader"
)

func widthsCIDFont(w *reader.Writer, n int) reader.Dict {
	list := make(reader.Array, n)
	for i := range list {
		list[i] = reader.Integer(250)
	}
	kid := reader.Dict{"Subtype": reader.Name("CIDFontType2"), "DW": reader.Integer(1000),
		"W": reader.Array{reader.Integer(0), list}}
	return reader.Dict{"Subtype": reader.Name("Type0"), "DescendantFonts": reader.Array{w.Add(kid)}}
}

// A /W array the document's account refuses is a refusal the font reports: the
// widths are dropped (the default width answers) AND Err() says why. It used to
// drop them with Err() nil, a font that says it is narrower than it is.
func TestWidthsTheAccountRefusesAreReported(t *testing.T) {
	build := func(w *reader.Writer) reader.Dict { return widthsCIDFont(w, 2000) }

	d, dict := fontIn(t, build)
	f := Read(d, dict)
	if f.Width(5) != 0.25 || f.Err() != nil {
		t.Fatalf("control: Width(5)=%v Err=%v, want 0.25 and nil", f.Width(5), f.Err())
	}

	// The hook's error need not wrap reader.ErrOverBudget.
	d, dict = fontIn(t, build)
	d.SetDecodeBudget(reader.DecodeBudget{Charge: func(n int64) error {
		if n >= 100000 {
			return errors.New("no")
		}
		return nil
	}})
	f = Read(d, dict)
	if !errors.Is(f.Err(), reader.ErrOverBudget) {
		t.Errorf("hook refusal: Err() = %v, want reader.ErrOverBudget", f.Err())
	}
	if f.Width(5) == 0.25 {
		t.Errorf("the refused widths were kept")
	}

	// A caller's per-filter Limit is not the document's account: the widths are
	// kept, and nothing is refused.
	d, dict = fontIn(t, build)
	d.SetDecodeBudget(reader.DecodeBudget{Limit: 64 << 10})
	f = Read(d, dict)
	if f.Width(5) != 0.25 || f.Err() != nil {
		t.Errorf("Limit only: Width(5)=%v Err=%v, want 0.25 and nil", f.Width(5), f.Err())
	}
}

// floatArray gives nothing - nil, not an empty slice - for what is not an array
// of numbers, and the account takes a charge with no hook installed.
func TestFloatArrayReadsNumbersOrNothing(t *testing.T) {
	f := fontDoc(t, func(w *reader.Writer) reader.Dict {
		return reader.Dict{"Subtype": reader.Name("Type1")}
	})
	if got := f.floatArray(reader.Integer(3)); got != nil {
		t.Errorf("a number is not an array: %v", got)
	}
	if got := f.floatArray(reader.Array{reader.Integer(1), reader.Name("x")}); got != nil {
		t.Errorf("a name is not a number: %v", got)
	}
	if got := f.floatArray(reader.Array{reader.Integer(1), reader.Real(2.5)}); len(got) != 2 || got[1] != 2.5 {
		t.Errorf("numbers: %v", got)
	}
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("charging with no hook installed panicked: %v", r)
		}
	}()
	if !f.charge(1 << 40) {
		t.Errorf("no hook is no refusal")
	}
}

// A map of the most tokens is charged to the document's account while it is
// tokenised, and refused by it; without a hook it is read as before.
func TestCMapTokensAreChargedToTheAccount(t *testing.T) {
	data := bytes.Repeat([]byte("<>"), maxCMapBytes/2)
	var charged int64
	toks, ok := cmapTokens(data, func(n int64) bool { charged += n; return true })
	if !ok || len(toks) != maxCMapTokens {
		t.Fatalf("ok=%v, %d tokens", ok, len(toks))
	}
	if want := int64(maxCMapTokens) * cmapTokenCost; charged < want {
		t.Errorf("charged %d, want at least %d", charged, want)
	}
	left := 3
	toks, ok = cmapTokens(data, func(int64) bool { left--; return left >= 0 })
	if ok || toks != nil {
		t.Errorf("a refused account gave ok=%v, %d tokens", ok, len(toks))
	}
	if left > -1 {
		t.Errorf("tokenising went on after the refusal")
	}
	if m, n := readCMapCharged(data, func(int64) bool { return false }); m != nil || n != 0 {
		t.Errorf("a refused map was read: %d entries", len(m))
	}
}

// The /ToUnicode of a font whose account refuses its tokens is a refusal the
// font reports.
func TestAToUnicodeTheAccountRefusesIsReported(t *testing.T) {
	data := bytes.Repeat([]byte("<>"), maxCMapBytes/2)
	build := func(w *reader.Writer) reader.Dict {
		return reader.Dict{"Subtype": reader.Name("Type1"), "ToUnicode": w.Add(&reader.Stream{Dict: reader.Dict{}, Raw: data})}
	}
	d, dict := fontIn(t, build)
	d.SetDecodeBudget(reader.DecodeBudget{Charge: func(n int64) error { return errors.New("no") }})
	f := Read(d, dict)
	if !errors.Is(f.Err(), reader.ErrOverBudget) {
		t.Errorf("Err() = %v, want reader.ErrOverBudget", f.Err())
	}
}
