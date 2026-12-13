package pdffont

import (
	"math/rand"
	"testing"
)

// scanWidth is the reference: the later run wins, a linear scan from the end.
func scanWidth(runs []widthRun, code int) (float64, bool) {
	for i := len(runs) - 1; i >= 0; i-- {
		if r := runs[i]; code >= r.first && code <= r.last {
			return r.w, true
		}
	}
	return 0, false
}

func TestR17WidthIndexEqualsTheScan(t *testing.T) {
	rng := rand.New(rand.NewSource(17))
	for round := 0; round < 300; round++ {
		n := 1 + rng.Intn(40)
		runs := make([]widthRun, n)
		for i := range runs {
			a := rng.Intn(200)
			runs[i] = widthRun{a, a + rng.Intn(60), float64(rng.Intn(4)) + 1}
		}
		segs := buildWidthIndex(runs)
		for i, s := range segs {
			if s.lo > s.hi || (i > 0 && segs[i-1].hi >= s.lo) {
				t.Fatalf("round %d: segments %+v are not disjoint and sorted", round, segs)
			}
		}
		for c := -2; c < 270; c++ {
			gw, gok := lookupWidth(segs, c)
			ww, wok := scanWidth(runs, c)
			if gw != ww || gok != wok {
				t.Fatalf("round %d code %d: index %v,%v scan %v,%v (runs %+v)", round, c, gw, gok, ww, wok, runs)
			}
		}
	}
	if buildWidthIndex(nil) != nil {
		t.Fatal("no runs, some segments")
	}
}

// A font with no /W runs costs nothing: the index is nil and building it
// allocates nothing (the guard on an empty run list).
func TestR17NoRunsBuildNoIndex(t *testing.T) {
	if s := buildWidthIndex(nil); s != nil {
		t.Fatalf("index of no runs = %v", s)
	}
	allocs := testing.AllocsPerRun(100, func() { _ = buildWidthIndex(nil) })
	if allocs != 0 {
		t.Fatalf("%v allocations for no runs", allocs)
	}
}

// Width must not walk the run list: with the runs gone the index still
// answers, and it holds at most two segments per run.
func TestR17WidthDoesNotScanTheRuns(t *testing.T) {
	runs := make([]widthRun, maxWidthRuns)
	for i := range runs {
		runs[i] = widthRun{i, i, float64(i%7) + 1}
	}
	f := &Font{runs: runs}
	f.segs = buildWidthIndex(f.runs)
	f.runs = nil
	if len(f.segs) > 2*maxWidthRuns {
		t.Fatalf("%d segments for %d runs", len(f.segs), maxWidthRuns)
	}
	if w, ok := f.widthOf(5); !ok || w != 6 {
		t.Fatalf("widthOf(5) = %v, %v", w, ok)
	}
	if _, ok := f.widthOf(maxWidthRuns + 5); ok {
		t.Fatal("a code in no run has a width")
	}
	var sum float64
	allocs := testing.AllocsPerRun(100, func() {
		for c := 0; c < 1000; c++ {
			w, _ := f.widthOf(c * 16)
			sum += w
		}
	})
	if allocs != 0 {
		t.Fatalf("%v allocations per lookup pass", allocs)
	}
}
