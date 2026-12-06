package pdffont

import (
	"fmt"
	"runtime/metrics"
	"strings"
	"testing"
	"time"
)

// THE ORACLE for ToUnicode maps. Each round found a way for a small map to
// build a large answer, because each fix bounded the site its reviewer named.
// This test names no site: it reads a map, and asserts that what the process
// ALLOCATED stays within a stated multiple of what was CHARGED, and that the
// wall time does too:
//
//	allocated <= oracleK * charged + oracleC
//	wall      <= oracleNsPerByte * charged + oracleWall
//
// charged is the text account's spend (every destination string, where it is
// built) plus oracleTokenCost per input byte (the tokenizer's 48-byte token per
// two bytes). A path that builds text without charging it grows the left side
// and not the right, and the oracle goes red whatever the path is.
const (
	oracleK         = 8
	oracleC         = 16 << 20
	oracleTokenCost = 24
	oracleNsPerByte = 400
	oracleWall      = 2 * time.Second
)

func oracleHeapAllocs() uint64 {
	s := []metrics.Sample{{Name: "/gc/heap/allocs:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

func oracleCheck(tb testing.TB, what string, data []byte) {
	tb.Helper()
	before := oracleHeapAllocs()
	start := time.Now()
	m, spent := readCMap(data)
	wall := time.Since(start)
	allocated := int64(oracleHeapAllocs() - before)
	charged := int64(spent) + oracleTokenCost*int64(len(data))
	if limit := oracleK*charged + oracleC; allocated > limit {
		tb.Errorf("%s (%d-byte map): allocated %d bytes, charged %d: more than %d*charged+%d = %d",
			what, len(data), allocated, charged, oracleK, int64(oracleC), limit)
	}
	if limit := oracleNsPerByte*time.Duration(charged) + oracleWall; wall > limit {
		tb.Errorf("%s (%d-byte map): took %v for %d bytes charged", what, len(data), wall, charged)
	}
	retained := 0
	for _, s := range m {
		retained += len(s)
	}
	if retained > spent {
		tb.Errorf("%s: the map holds %d bytes of text but only %d were charged", what, retained, spent)
	}
	if testing.Verbose() {
		tb.Logf("%s: map %d B, charged %d B, allocated %d B (%.1fx), text %d B, wall %v",
			what, len(data), charged, allocated, float64(allocated)/float64(max(charged, 1)), retained, wall)
	}
}

func oracleLongBase(ranges, runes int) []byte {
	var b strings.Builder
	b.WriteString("beginbfrange\n")
	for r := 0; r < ranges; r++ {
		fmt.Fprintf(&b, "<0%d0000> <0%dFFFF> <%s>\n", r, r, strings.Repeat("4E00", runes))
	}
	b.WriteString("endbfrange\n")
	return []byte(b.String())
}

func oracleRepros() map[string][]byte {
	var chars strings.Builder
	chars.WriteString("beginbfchar\n")
	for i := 0; i < 20000; i++ {
		fmt.Fprintf(&chars, "<%04X> <%s>\n", i, strings.Repeat("0041", 100))
	}
	chars.WriteString("endbfchar\n")
	var arr strings.Builder
	arr.WriteString("beginbfrange\n<0000> <FFFF> [")
	for i := 0; i < 30000; i++ {
		arr.WriteString("<00410042> ")
	}
	arr.WriteString("]\nendbfrange\n")
	return map[string][]byte{
		"r10 long base 1x250":    oracleLongBase(1, 250),
		"r10 long base 1x1000":   oracleLongBase(1, 1000),
		"r10 long base 4x1000":   oracleLongBase(4, 1000),
		"r10 long base 4x2000":   oracleLongBase(4, 2000),
		"long strings by bfchar": []byte(chars.String()),
		"array of pairs":         []byte(arr.String()),
		"many short ranges":      []byte(strings.Repeat("beginbfrange\n<0000> <FFFF> <0041>\nendbfrange\n", 40)),
		"ordinary":               []byte("beginbfchar\n<01> <0041>\nendbfchar\nbeginbfrange\n<10> <20> <0061>\nendbfrange\n"),
	}
}

func TestOracleOnTheToUnicodeRepros(t *testing.T) {
	for name, data := range oracleRepros() {
		oracleCheck(t, name, data)
	}
}

// FuzzOracle holds the same assertion for any map.
func FuzzOracle(f *testing.F) {
	for _, data := range oracleRepros() {
		f.Add(data)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		oracleCheck(t, "fuzz", data)
	})
}

func TestTextMeterCapsOneStringAndTheSum(t *testing.T) {
	m := &textMeter{left: 3 * toUnicodeEntryCost}
	if m.take(maxToUnicodeString + 1) {
		t.Error("a string over the per-string cap was accepted")
	}
	if !m.take(0) || !m.take(0) || !m.take(0) {
		t.Error("three empty entries should fit")
	}
	if m.take(0) {
		t.Error("an entry past the account was accepted")
	}
}

// The guard on a long base is a cost bound, not a correctness one (the first
// string it would build is refused by the per-string cap anyway): without it
// every range copies the base once more before being refused. Measured with
// the guard: 1282 allocations for 100 ranges (the tokenizer's); without it, two
// more per range, 1482.
func TestALongBaseIsNotCopiedBeforeItIsRefused(t *testing.T) {
	data := oracleLongBase(100, 1000)
	got := testing.AllocsPerRun(5, func() { ReadToUnicode(data) })
	if got > allocsLongBaseCeiling {
		t.Errorf("100 long-base ranges cost %.0f allocations, over %d: the base is being copied before it is refused", got, allocsLongBaseCeiling)
	}
}

// The guard's edge: a base of exactly maxToUnicodeString/4 runes is kept, one
// rune more is dropped (each rune is at most four bytes, so what is kept always
// fits the per-string cap).
func TestTheLongBaseGuardIsExactlyAtTheEdge(t *testing.T) {
	edge := maxToUnicodeString / 4
	for runes, want := range map[int]bool{edge - 1: true, edge: true, edge + 1: false} {
		data := []byte("beginbfrange <00> <01> <" + strings.Repeat("0041", runes) + "> endbfrange")
		got := len(ReadToUnicode(data)) == 2
		if got != want {
			t.Errorf("base of %d runes: kept=%v, want %v", runes, got, want)
		}
	}
}

func TestALongBaseIsDroppedAndTheRangeSkipped(t *testing.T) {
	long := oracleLongBase(1, 1000)
	if m := ReadToUnicode(long); len(m) != 0 {
		t.Errorf("a 1000-rune base produced %d entries", len(m))
	}
	// A range after it still reads.
	data := append(append([]byte{}, long...), "beginbfrange <41> <43> <0061> endbfrange"...)
	if m := ReadToUnicode(data); m[0x42] != "b" {
		t.Errorf("the range after a dropped one was lost: %v", m)
	}
}
