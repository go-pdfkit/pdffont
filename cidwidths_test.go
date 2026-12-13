package pdffont

import (
	"errors"
	"testing"

	"github.com/go-pdfkit/reader"
)

func widthsFont(t *testing.T, arr reader.Array, bud *reader.DecodeBudget) *Font {
	t.Helper()
	d, dict := fontIn(t, func(w *reader.Writer) reader.Dict {
		kid := w.Add(reader.Dict{"Type": reader.Name("Font"), "Subtype": reader.Name("CIDFontType2"), "W": arr})
		return reader.Dict{"Type": reader.Name("Font"), "Subtype": reader.Name("Type0"),
			"DescendantFonts": reader.Array{kid}}
	})
	if bud != nil {
		d.SetDecodeBudget(*bud)
	}
	return Read(d, dict)
}

func run(first, last int64, w int64) reader.Array {
	return reader.Array{reader.Integer(first), reader.Integer(last), reader.Integer(w)}
}

// A run is three numbers in the file and stays three numbers: it is not
// expanded to one map entry per identifier.
func TestACIDWidthRunIsKeptAsARange(t *testing.T) {
	f := widthsFont(t, run(0, 1<<20-1, 500), nil)
	if len(f.widths) != 0 || len(f.runs) != 1 {
		t.Fatalf("%d entries, %d runs", len(f.widths), len(f.runs))
	}
	if got := f.Width(7); got != 0.5 {
		t.Fatalf("width of 7 = %v", got)
	}
	if !f.HasWidth(65535) || f.HasWidth(65536) {
		t.Fatal("a run reaches 65535 and no further")
	}
	if got := f.HeldBytes(); got != widthRunBytes {
		t.Fatalf("HeldBytes %d, want %d", got, widthRunBytes)
	}
}

func TestCIDWidthsHeldBytesCountsListEntries(t *testing.T) {
	f := widthsFont(t, reader.Array{reader.Integer(10), reader.Array{reader.Integer(300), reader.Integer(400)}}, nil)
	if f.Width(11) != 0.4 || f.HeldBytes() != 2*widthEntryB {
		t.Fatalf("width %v, HeldBytes %d", f.Width(11), f.HeldBytes())
	}
}

func TestCIDWidthsListCutToTwoByteIdentifiers(t *testing.T) {
	f := widthsFont(t, reader.Array{reader.Integer(65535), reader.Array{reader.Integer(1), reader.Integer(2), reader.Integer(3)}}, nil)
	if len(f.widths) != 1 || f.Width(65535) != 0.001 {
		t.Fatalf("%d entries, width %v", len(f.widths), f.Width(65535))
	}
	g := widthsFont(t, reader.Array{reader.Integer(-1), reader.Array{reader.Integer(1), reader.Integer(2)}}, nil)
	if len(g.widths) != 1 || g.Width(0) != 0.002 {
		t.Fatalf("%d entries, width %v", len(g.widths), g.Width(0))
	}
}

func TestCIDWidthRunCutToWhatCanBeAsked(t *testing.T) {
	f := widthsFont(t, run(-5, 3, 500), nil)
	if len(f.runs) != 1 || f.runs[0].first != 0 || !f.HasWidth(0) || f.HasWidth(4) {
		t.Fatalf("%+v", f.runs)
	}
	if g := widthsFont(t, run(9, 3, 500), nil); len(g.runs) != 0 {
		t.Fatal("an empty run was kept")
	}
}

func TestCIDWidthRunsAreCappedAndTheLastWins(t *testing.T) {
	var arr reader.Array
	for i := 0; i < maxWidthRuns+10; i++ {
		arr = append(arr, run(0, 5, int64(i))...)
	}
	f := widthsFont(t, arr, nil)
	if len(f.runs) != maxWidthRuns {
		t.Fatalf("%d runs", len(f.runs))
	}
	if got := f.Width(3); got != float64(maxWidthRuns-1)/1000 {
		t.Fatalf("width %v", got)
	}
	// An identifier named alone beats a run.
	g := widthsFont(t, append(run(0, 5, 100), reader.Integer(2), reader.Array{reader.Integer(900)}), nil)
	if g.Width(2) != 0.9 || g.Width(3) != 0.1 {
		t.Fatalf("%v %v", g.Width(2), g.Width(3))
	}
}

func TestCIDWidthsAreChargedAndRefusedWithTheDocumentBudget(t *testing.T) {
	var charged int64
	f := widthsFont(t, run(0, 100, 500), &reader.DecodeBudget{Limit: 1 << 20, Charge: func(n int64) error { charged += n; return nil }})
	// The reader's own parse charge rides on the same hook: at least the run.
	if charged < widthRunBytes || len(f.runs) != 1 {
		t.Fatalf("charged %d, %d runs", charged, len(f.runs))
	}
	refuse := errors.New("no")
	f = widthsFont(t, run(0, 100, 500), &reader.DecodeBudget{Limit: 1 << 20, Charge: func(int64) error { return refuse }})
	if len(f.runs) != 0 || f.HeldBytes() != 0 || f.Width(5) != 1 {
		t.Fatalf("a refused account kept %d runs", len(f.runs))
	}
	if !errors.Is(f.Err(), reader.ErrOverBudget) || !errors.Is(f.Err(), refuse) {
		t.Fatalf("a refused account is reported as %v", f.Err())
	}
	// The per-filter Limit is not the document's account: it does not take the
	// widths away, and refuses nothing.
	f = widthsFont(t, run(0, 100, 500), &reader.DecodeBudget{Limit: widthRunBytes - 1})
	if len(f.runs) != 1 || f.Err() != nil {
		t.Fatalf("a limit alone dropped the widths: %d runs, %v", len(f.runs), f.Err())
	}
}
