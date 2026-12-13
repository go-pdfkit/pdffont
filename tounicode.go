package pdffont

import (
	"strings"
	"unicode/utf16"

	"github.com/go-pdfkit/reader"
)

// readToUnicode reads the font's /ToUnicode map, which is the one thing in a
// PDF that says what its text actually says. Without it a page can be drawn
// but not read: a subsetted font naming its glyphs by number carries no other
// clue.
func (f *Font) readToUnicode() map[int]string {
	stream, ok := reader.ToStream(f.resolve(f.dict.Get("ToUnicode")))
	if !ok {
		return nil
	}
	// Decoded under the DOCUMENT's budget (its limit and its charge hook) and
	// under this map's own, far smaller ceiling: a CMap that inflates past
	// maxCMapBytes is refused while it inflates, never tokenised.
	dec := f.doc.DecodeStreamRecoveringLimit(stream, maxCMapBytes)
	if dec.Recovered || dec.Image != "" {
		f.refused(dec.Cause)
		return nil
	}
	// The tokens are charged as they are built, a chunk at a time: an empty <>
	// is two bytes and a 48-byte token, so a 4 MiB map of them allocated 257 MiB
	// that no account saw.
	out, _ := readCMapCharged(dec.Data, f.charge)
	return out
}

// cmapTokenCost is what one token costs while the map is tokenised: the struct,
// its text or digits, and the growth of the slice that holds it.
const cmapTokenCost = 128

// cmapChunk is how many tokens are built between two charges.
const cmapChunk = 1024

// maxCMapBytes is the largest decoded /ToUnicode map read, 4 MiB.
//
// The 5 338 maps measured for [maxToUnicodeEntries] have a largest of 65 536
// codes, about 1.3 MiB; 4 MiB is three times that. The decode used to be bound
// only by the document's budget (64 MiB by default), and the tokenizer builds
// one 48-byte token per two bytes of input, so a 64 MiB map held 1.5 GiB of
// tokens before the entry cap was ever consulted.
const maxCMapBytes = 4 << 20

// maxCMapTokens is how many tokens one map is cut into: three per entry at the
// entry cap, with room for the block keywords. Past it the rest is ignored.
const maxCMapTokens = 4 * maxToUnicodeEntries

// ReadToUnicode decodes a ToUnicode CMap: a little PostScript program whose
// only meaningful parts are the bfchar and bfrange blocks saying which
// characters each code stands for.
func ReadToUnicode(data []byte) map[int]string {
	out, _ := readCMap(data)
	return out
}

// readCMap is ReadToUnicode, also returning the bytes charged to its account
// (the oracle's measure).
func readCMap(data []byte) (map[int]string, int) {
	return readCMapCharged(data, nil)
}

// readCMapCharged is readCMap with the tokens charged to charge, when given; a
// refusal stops the tokenising and the map is dropped, never half read.
func readCMapCharged(data []byte, charge func(int64) bool) (map[int]string, int) {
	out := map[int]string{}
	// A refused account gives no tokens, and no tokens give no map.
	toks, _ := cmapTokens(data, charge)
	m := &textMeter{left: maxToUnicodeText}
	for i := 0; i < len(toks); i++ {
		switch toks[i].word {
		case "beginbfchar":
			i = readBFChar(toks, i+1, out, m)
		case "beginbfrange":
			i = readBFRange(toks, i+1, out, m)
		}
	}
	spent := maxToUnicodeText - m.left
	if len(out) == 0 {
		return nil, spent
	}
	return out, spent
}

// maxToUnicodeEntries is how many codes one map may name.
//
// A bfrange names a run of codes in about twenty bytes, and only the width of
// a single run was bounded — not how many runs a map could hold. So the size
// of the answer had nothing to do with the size of the question: 585 bytes
// produced 655 360 entries in 2.3 seconds, and 10 655 bytes produced
// 13 107 200 entries and a gigabyte. Every font on every page is read this
// way, so that was a gigabyte per font.
//
// The bound is not a guess. Across 5 338 /ToUnicode maps taken out of real
// documents — arXiv figures, government forms, and mozilla's pdf.js corpus —
// the median names 13 codes, the 99th percentile names 538, and the largest
// names exactly 65 536: one whole two-byte code space, which is as many codes
// as a font of that shape can have. This allows four times that, so a
// document has to be malformed or hostile to reach it, and a map that does is
// cut off there rather than being allowed to ask for everything.
const maxToUnicodeEntries = 1 << 18

// maxToUnicodeString is the longest text one code may stand for, in bytes of
// UTF-8. Real maps name a ligature or a few combining marks; the 5 338 measured
// for [maxToUnicodeEntries] stay far below this. A longer value is dropped, not
// cut: half a text is a wrong text.
const maxToUnicodeString = 256

// maxToUnicodeText is the account every string a map builds is charged to: the
// bytes of each destination text plus toUnicodeEntryCost for the entry that
// holds it. ⛔ The entry cap bounded how MANY strings, and the first version of
// this account bounded the sum of the SHORT ones only; a bfrange whose base is
// long copied that base once per code (a 16 KB map retained 819 MB). Every text
// is charged where it is built, so the retained size follows from the account
// whatever shape the map has: at most maxToUnicodeText bytes of text.
const maxToUnicodeText = 8 << 20

// toUnicodeEntryCost is what one map entry holds besides its text: the key, the
// string header and the map's growth slack.
const toUnicodeEntryCost = 64

// A textMeter is the account of one ReadToUnicode call.
type textMeter struct{ left int }

// take charges one destination text of n bytes, and reports whether it fits
// both the per-string cap and what is left of the account.
func (m *textMeter) take(n int) bool {
	cost := n + toUnicodeEntryCost
	if n > maxToUnicodeString || cost > m.left {
		return false
	}
	m.left -= cost
	return true
}

// A cmapToken is one piece of such a program: a hexadecimal string, an array
// bracket, or a bare word.
type cmapToken struct {
	word  string
	hex   []byte
	isHex bool
}

// cmapTokens cuts the program up. Only three shapes matter — a hexadecimal
// string, a bracket, and a word — and everything else can be a word.
//
// charge, when not nil, is asked for cmapTokenCost bytes per token before each
// chunk of cmapChunk is built; false from it stops the work and the result is
// refused.
func cmapTokens(b []byte, charge func(int64) bool) ([]cmapToken, bool) {
	var out []cmapToken
	covered := 0 // tokens already paid for
	for i := 0; i < len(b) && len(out) < maxCMapTokens; {
		if charge != nil && len(out) >= covered {
			if !charge(cmapChunk * cmapTokenCost) {
				return nil, false
			}
			covered += cmapChunk
		}
		c := b[i]
		switch {
		case c == '%':
			for i < len(b) && b[i] != '\n' && b[i] != '\r' {
				i++
			}
		case c == '<':
			j := i + 1
			for j < len(b) && b[j] != '>' {
				j++
			}
			out = append(out, cmapToken{hex: unhexBytes(b[i+1 : min(j, len(b))]), isHex: true})
			i = min(j+1, len(b))
		case c == '[' || c == ']':
			out = append(out, cmapToken{word: string(c)})
			i++
		case c <= ' ':
			i++
		default:
			j := i
			for j < len(b) && b[j] > ' ' && b[j] != '<' && b[j] != '[' && b[j] != ']' && b[j] != '%' {
				j++
			}
			out = append(out, cmapToken{word: string(b[i:j])})
			i = j
		}
	}
	return out, true
}

// readBFChar reads pairs of "code, what it stands for" up to the block's end.
func readBFChar(toks []cmapToken, i int, out map[int]string, m *textMeter) int {
	for i+1 < len(toks) {
		if toks[i].word == "endbfchar" {
			return i
		}
		// No entry-count check here: the text account refuses at 131 072
		// entries (8 MiB / toUnicodeEntryCost), under maxToUnicodeEntries.
		if !toks[i].isHex || !toks[i+1].isHex {
			return i
		}
		if s := textOf(toks[i+1].hex); m.take(len(s)) {
			out[codeOf(toks[i].hex)] = s
		}
		i += 2
	}
	return i
}

// readBFRange reads runs of codes: either a first character the run counts on
// from, or a list naming each one.
func readBFRange(toks []cmapToken, i int, out map[int]string, m *textMeter) int {
	for i+2 < len(toks) {
		if toks[i].word == "endbfrange" {
			return i
		}
		if !toks[i].isHex || !toks[i+1].isHex {
			return i
		}
		lo, hi := codeOf(toks[i].hex), codeOf(toks[i+1].hex)
		if hi < lo || hi-lo > 1<<16 {
			return i
		}
		switch {
		case toks[i+2].isHex:
			base := utf16Runes(toks[i+2].hex)
			// A base longer than the per-string cap in runes is never copied
			// (each rune is at most four bytes, so what is built fits the cap).
			if len(base) > maxToUnicodeString/4 {
				i += 3
				continue
			}
			for c := lo; c <= hi && len(out) < maxToUnicodeEntries; c++ {
				// Every code of the run holds its own copy of the base, so each
				// is charged where it is built.
				s := countOn(base, c-lo)
				if !m.take(len(s)) {
					break
				}
				out[c] = s
			}
			i += 3
		case toks[i+2].word == "[":
			j := i + 3
			for c := lo; c <= hi && j < len(toks) && toks[j].word != "]"; c++ {
				if toks[j].isHex && len(out) < maxToUnicodeEntries {
					if s := textOf(toks[j].hex); m.take(len(s)) {
						out[c] = s
					}
				}
				j++
			}
			for j < len(toks) && toks[j].word != "]" {
				j++
			}
			i = j + 1
		default:
			return i
		}
	}
	return i
}

// codeOf reads a code, which is one or two bytes written as hexadecimal.
func codeOf(b []byte) int {
	v := 0
	for _, c := range b {
		v = v<<8 | int(c)
	}
	return v
}

// textOf reads what a code stands for: characters written as sixteen-bit
// units, the way the format carries text.
func textOf(b []byte) string {
	return string(utf16Runes(b))
}

// utf16Runes decodes the sixteen-bit units a ToUnicode value is written in.
func utf16Runes(b []byte) []rune {
	units := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		units = append(units, uint16(b[i])<<8|uint16(b[i+1]))
	}
	return utf16.Decode(units)
}

// countOn is what the n'th code of a range stands for, counting on from the
// first: the last character moves and the rest stay, which is what the
// specification says a range means.
func countOn(base []rune, n int) string {
	if len(base) == 0 {
		return ""
	}
	out := append([]rune{}, base...)
	out[len(out)-1] += rune(n)
	return string(out)
}

// unhexBytes reads a hexadecimal string, ignoring whatever it was laid out
// with. An odd digit at the end is taken as the high half of a byte, which is
// what the format says.
func unhexBytes(b []byte) []byte {
	var digits []byte
	for _, c := range b {
		if isHexDigit(c) {
			digits = append(digits, hexVal(c))
		}
	}
	if len(digits)%2 == 1 {
		digits = append(digits, 0)
	}
	out := make([]byte, 0, len(digits)/2)
	for i := 0; i+1 < len(digits); i += 2 {
		out = append(out, digits[i]<<4|digits[i+1])
	}
	return out
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func hexVal(c byte) byte {
	switch {
	case c <= '9':
		return c - '0'
	case c <= 'F':
		return c - 'A' + 10
	default:
		return c - 'a' + 10
	}
}

// min is the smaller of two numbers.
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// TrimText tidies what a map gives back: the format allows a value to carry
// the replacement character or nothing at all, and neither is text.
func TrimText(s string) string {
	s = strings.TrimFunc(s, func(r rune) bool { return r == 0 || r == 0xFFFD })
	return s
}
