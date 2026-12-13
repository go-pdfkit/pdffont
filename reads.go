package pdffont

import (
	"fmt"

	"github.com/go-pdfkit/reader"
)

// Every read of the document's structure this package makes goes through the
// methods below, or hands its error to [Font.refused]: the reader refuses a load
// that passes its budget or its ceiling with an error, and an error dropped with
// a blank identifier reads as "there was nothing there" - a font that says it is
// narrower than it is, with Err() nil. errflow_r20_test.go is a tripwire for the common shapes (it does not
// prove no refusal is dropped; its doc comment lists what it does not hold), to
// be replaced by the fleet budgetgate rule.

// resolve follows an indirect reference. It gives nil for a load that failed,
// which no To* accepts, and records the failure when it is a refusal.
func (f *Font) resolve(o reader.Object) reader.Object {
	out, err := f.doc.Resolve(o)
	if err != nil {
		f.refused(err)
		return nil
	}
	return out
}

// charge puts n bytes this font is about to hold on the document's account, and
// reports whether the account took them. A refusal is the font's: the hook's own
// error need not wrap [reader.ErrOverBudget], so it is wrapped here, and Err()
// then reports it.
func (f *Font) charge(n int64) bool {
	b := f.doc.DecodeBudget()
	var err error
	if b.Charge != nil {
		err = b.Charge(n)
	}
	if err != nil {
		f.refused(fmt.Errorf("%w: %w", reader.ErrOverBudget, err))
		return false
	}
	return true
}

// getDict resolves an entry of a dictionary to a dictionary, as
// [reader.Document.GetDict] does, but with a refusal recorded.
func (f *Font) getDict(from reader.Dict, key reader.Name) (reader.Dict, bool) {
	return reader.ToDict(f.resolve(from.Get(key)))
}

// floatArray reads an array of numbers, or nothing.
func (f *Font) floatArray(o reader.Object) []float64 {
	arr, ok := reader.ToArray(f.resolve(o))
	if !ok {
		return nil
	}
	out := make([]float64, 0, len(arr))
	for _, e := range arr {
		v, ok := reader.ToFloat(f.resolve(e))
		if !ok {
			return nil
		}
		out = append(out, v)
	}
	return out
}
