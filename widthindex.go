package pdffont

import (
	"container/heap"
	"slices"
	"sort"
)

// widthSeg is a stretch of codes, lo through hi, that one run answers for.
type widthSeg struct {
	lo, hi int
	w      float64
}

// runHeap is a max-heap of run indexes: the later run wins a code.
type runHeap []int

func (h runHeap) Len() int           { return len(h) }
func (h runHeap) Less(i, j int) bool { return h[i] > h[j] }
func (h runHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *runHeap) Push(x any)        { *h = append(*h, x.(int)) }
func (h *runHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

// buildWidthIndex turns /W runs, which may overlap, into disjoint segments in
// code order, each carrying the width of the run that wins there (the later
// run). A lookup is then one binary search, whatever the number of runs: the
// run list is bounded (maxWidthRuns) but a scan of it per glyph is not, and a
// 130 KB file made it 8e9 comparisons.
func buildWidthIndex(runs []widthRun) []widthSeg {
	if len(runs) == 0 {
		return nil
	}
	cuts := make([]int, 0, 2*len(runs))
	for _, r := range runs {
		cuts = append(cuts, r.first, r.last+1)
	}
	slices.Sort(cuts)
	cuts = slices.Compact(cuts)
	byStart := make([]int, len(runs))
	for i := range byStart {
		byStart[i] = i
	}
	sort.SliceStable(byStart, func(a, b int) bool { return runs[byStart[a]].first < runs[byStart[b]].first })
	var (
		segs []widthSeg
		h    runHeap
		next int
	)
	for i := 0; i+1 < len(cuts); i++ {
		lo, hi := cuts[i], cuts[i+1]-1
		for next < len(byStart) && runs[byStart[next]].first <= lo {
			heap.Push(&h, byStart[next])
			next++
		}
		for len(h) > 0 && runs[h[0]].last < lo {
			heap.Pop(&h) // lazy deletion: a run that ended before this stretch
		}
		if len(h) == 0 {
			continue
		}
		w := runs[h[0]].w
		if n := len(segs); n > 0 && segs[n-1].hi+1 == lo && segs[n-1].w == w {
			segs[n-1].hi = hi
			continue
		}
		segs = append(segs, widthSeg{lo, hi, w})
	}
	return segs
}

// lookup finds the segment holding code by binary search.
func lookupWidth(segs []widthSeg, code int) (float64, bool) {
	i := sort.Search(len(segs), func(i int) bool { return segs[i].hi >= code })
	if i < len(segs) && segs[i].lo <= code {
		return segs[i].w, true
	}
	return 0, false
}
