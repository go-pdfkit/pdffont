package pdffont

import (
	"math"
	"testing"

	"github.com/go-pdfkit/reader"
)

func TestSpaceWidth(t *testing.T) {
	simple := func(extra reader.Dict) func(*reader.Writer) reader.Dict {
		return func(*reader.Writer) reader.Dict {
			d := reader.Dict{"Subtype": reader.Name("Type1"), "Encoding": reader.Name("WinAnsiEncoding")}
			for k, v := range extra {
				d[k] = v
			}
			return d
		}
	}
	// A composite font with the given /W and /ToUnicode, and a /DW of a whole em.
	composite := func(widths reader.Array, cmap string) func(*reader.Writer) reader.Dict {
		return func(w *reader.Writer) reader.Dict {
			kid := reader.Dict{"Subtype": reader.Name("CIDFontType2"), "DW": reader.Integer(1000), "W": widths}
			d := reader.Dict{"Subtype": reader.Name("Type0"), "Encoding": reader.Name("Identity-H"),
				"DescendantFonts": reader.Array{w.Add(kid)}}
			if cmap != "" {
				d["ToUnicode"] = w.Add(&reader.Stream{Dict: reader.Dict{}, Raw: []byte(cmap)})
			}
			return d
		}
	}
	for _, c := range []struct {
		name   string
		build  func(*reader.Writer) reader.Dict
		want   float64
		stated bool
	}{
		{"a simple font's code 32",
			simple(reader.Dict{"FirstChar": reader.Integer(32), "Widths": widthArray(278, 500)}), 0.278, true},
		{"widths that begin past 32",
			simple(reader.Dict{"FirstChar": reader.Integer(65), "Widths": widthArray(600)}), 0, false},
		{"a width of zero",
			simple(reader.Dict{"FirstChar": reader.Integer(32), "Widths": widthArray(0)}), 0, false},
		{"a negative width",
			simple(reader.Dict{"FirstChar": reader.Integer(32), "Widths": widthArray(-250)}), 0, false},
		{"no widths at all", simple(nil), 0, false},
		{"a space the document moved to another code",
			simple(reader.Dict{"FirstChar": reader.Integer(1), "Widths": widthArray(333),
				"Encoding": reader.Dict{"Differences": reader.Array{reader.Integer(1), reader.Name("space")}}}), 0.333, true},
		{"code 32 that is not a space",
			simple(reader.Dict{"FirstChar": reader.Integer(32), "Widths": widthArray(900),
				"Encoding": reader.Dict{"Differences": reader.Array{reader.Integer(32), reader.Name("A")}}}), 0, false},
		{"a composite font's space, past the codes of one byte",
			composite(reader.Array{reader.Integer(32), widthArray(900), reader.Integer(600), widthArray(250)},
				"beginbfchar <0020> <0041> <0258> <0020> endbfchar"), 0.25, true},
		{"the lowest of several composite spaces that has a width",
			composite(reader.Array{reader.Integer(5), widthArray(300), reader.Integer(9), widthArray(400)},
				"beginbfchar <0003> <0020> <0009> <0020> <0005> <0020> endbfchar"), 0.3, true},
		{"a composite space left to /DW",
			composite(reader.Array{}, "beginbfchar <0003> <0020> endbfchar"), 0, false},
		{"a composite font with no map",
			composite(reader.Array{reader.Integer(32), widthArray(900)}, ""), 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := fontDoc(t, c.build)
			// Twice: the second answer is the kept one.
			for range 2 {
				if got, stated := f.SpaceWidth(); got != c.want || stated != c.stated {
					t.Errorf("SpaceWidth() = %v, %v, want %v, %v", got, stated, c.want, c.stated)
				}
			}
		})
	}
}

// A code only the embedded program names is asked for once a program has been
// handed in, so an answer found before that is not kept past it.
func TestSpaceWidthAfterAFallback(t *testing.T) {
	f := fontDoc(t, func(*reader.Writer) reader.Dict {
		return reader.Dict{"Subtype": reader.Name("Type1"), "FirstChar": reader.Integer(1),
			"Widths": widthArray(333)}
	})
	if _, stated := f.SpaceWidth(); stated {
		t.Fatal("a space before anything names one")
	}
	f.SetFallback(func(code int) (string, bool) { return " ", code == 1 })
	if got, stated := f.SpaceWidth(); got != 0.333 || !stated {
		t.Errorf("SpaceWidth() = %v, %v, want 0.333, true", got, stated)
	}
}

// A width no line can be measured against is no width.
func TestSpaceWidthThatIsNotAFiniteNumber(t *testing.T) {
	for _, w := range []float64{math.NaN(), math.Inf(1)} {
		f := &Font{widths: map[int]float64{32: w}, toUni: map[int]string{32: " "}, kind: Composite}
		if got, stated := f.SpaceWidth(); stated {
			t.Errorf("SpaceWidth() = %v, %v for a width of %v", got, stated, w)
		}
	}
}
