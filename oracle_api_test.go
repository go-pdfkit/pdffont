package pdffont

import (
	"fmt"
	"go/ast"
	goparser "go/parser"
	gotoken "go/token"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-pdfkit/reader"
)

// The ToUnicode oracle guards what it drives. Round 11 found that the entry
// points that take a FONT (Read, Font.Codes/Width/Text/Program, NamedEncoding)
// were driven by no oracle at all. This file derives the exported API from the
// package's own source, not from a list somebody keeps, and fails when an
// exported function or method is neither exercised by exerciseAPI (which calls
// touch) nor exempted below with a reason: a new entry point is RED until the
// oracle runs it. It also asserts the heap and wall bound of a hostile font
// document, in terms of the size of the file that carries it.

var (
	touchMu sync.Mutex
	touched = map[string]bool{}
)

// touch records that the oracle exercised the named entry point ("Func" or
// "Type.Method").
func touch(name string) {
	touchMu.Lock()
	touched[name] = true
	touchMu.Unlock()
}

// apiExempt: exported names the oracle does not drive, with why. Empty: every
// one is driven.
var apiExempt = map[string]string{}

// exportedAPI lists every exported function and method of the package's
// non-test files, by parsing them.
func exportedAPI(tb testing.TB) []string {
	tb.Helper()
	fset := gotoken.NewFileSet()
	pkgs, err := goparser.ParseDir(fset, ".", func(fi fs.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		tb.Fatal(err)
	}
	var out []string
	for _, p := range pkgs {
		for _, f := range p.Files {
			for _, decl := range f.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || !fd.Name.IsExported() {
					continue
				}
				if fd.Recv == nil {
					out = append(out, fd.Name.Name)
					continue
				}
				t := fd.Recv.List[0].Type
				if s, ok := t.(*ast.StarExpr); ok {
					t = s.X
				}
				if id, ok := t.(*ast.Ident); ok && id.IsExported() {
					out = append(out, id.Name+"."+fd.Name.Name)
				}
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// exerciseAPI drives every exported entry point on a font read from dict.
func exerciseAPI(d *reader.Document, dict reader.Dict) {
	touch("Read")
	f := Read(d, dict)
	if f == nil {
		return
	}
	touch("Font.HeldBytes")
	_ = f.HeldBytes()
	touch("Font.Err")
	_ = f.Err()
	touch("Font.Kind")
	_ = f.Kind()
	touch("Font.Dict")
	_ = f.Dict()
	touch("Font.Descriptor")
	_ = f.Descriptor()
	touch("Font.Symbolic")
	_ = f.Symbolic()
	touch("Font.FontMatrix")
	_ = f.FontMatrix()
	touch("Font.CharProcs")
	_ = f.CharProcs()
	touch("Font.Type3Resources")
	_ = f.Type3Resources()
	touch("Font.SetFallback")
	f.SetFallback(func(code int) (string, bool) { return "", false })
	// Codes is the entry a content stream feeds: every byte value, twice over so
	// a two-byte code is formed.
	all := make([]byte, 0, 512)
	for i := 0; i < 256; i++ {
		all = append(all, byte(i), byte(255-i))
	}
	touch("Font.SpaceWidth")
	_, _ = f.SpaceWidth()
	touch("Font.Codes")
	codes := f.Codes(all)
	codes = append(codes, -1, 0, 255, 256, 65535, 65536, 1<<31-1, -1<<31)
	for _, c := range codes {
		touch("Font.Width")
		_ = f.Width(c)
		touch("Font.HasWidth")
		_ = f.HasWidth(c)
		touch("Font.GlyphName")
		_, _ = f.GlyphName(c)
		touch("Font.Text")
		_, _ = f.Text(c)
		touch("Font.Chosen")
		_ = f.Chosen(c)
		touch("Font.CIDToGID")
		_, _ = f.CIDToGID(c)
	}
	touch("Font.Program")
	_, _, _ = f.Program()
}

// exerciseFree drives the entry points that take no document.
func exerciseFree(data []byte) {
	touch("ReadToUnicode")
	_ = ReadToUnicode(data)
	touch("NamedEncoding")
	var fb [256]string
	for _, n := range []reader.Name{"WinAnsiEncoding", "MacRomanEncoding", "MacExpertEncoding", "StandardEncoding", "Identity-H", "", reader.Name(data)} {
		_ = NamedEncoding(n, fb)
	}
	touch("RuneOfGlyphName")
	touch("TextOfGlyphName")
	for _, n := range []string{"A", "uni0041", "u1F600", "uniD800", "g12", "a.alt", "", string(data)} {
		_, _ = RuneOfGlyphName(n)
		_, _ = TextOfGlyphName(n)
	}
	touch("StandardWidth")
	_, _ = StandardWidth(string(data), "A")
	_, _ = StandardWidth("Helvetica", string(data))
	touch("TrimText")
	_ = TrimText(string(data))
}

func TestOracleCoversTheExportedAPI(t *testing.T) {
	exerciseFree([]byte("beginbfchar <41> <03B1> endbfchar"))
	for _, dict := range apiFonts() {
		d, fd := fontIn(t, func(w *reader.Writer) reader.Dict { return dict(w) })
		exerciseAPI(d, fd)
	}
	var missing []string
	for _, name := range exportedAPI(t) {
		if touched[name] {
			continue
		}
		if _, ok := apiExempt[name]; ok {
			continue
		}
		missing = append(missing, name)
	}
	for name := range apiExempt {
		if touched[name] {
			t.Errorf("%s is exempted but the oracle exercises it: drop the exemption", name)
		}
	}
	if len(missing) > 0 {
		t.Errorf("exported entry points the oracle does not exercise (%d): %v", len(missing), missing)
	}
}

// apiFonts are font dictionaries of every kind the package reads.
func apiFonts() map[string]func(w *reader.Writer) reader.Dict {
	name := func(s string) reader.Name { return reader.Name(s) }
	return map[string]func(w *reader.Writer) reader.Dict{
		"simple": func(w *reader.Writer) reader.Dict {
			return reader.Dict{"Subtype": name("Type1"), "BaseFont": name("Helvetica"),
				"FirstChar": reader.Integer(32), "Widths": widthArray(250, 300, 400),
				"Encoding": reader.Dict{"BaseEncoding": name("WinAnsiEncoding"),
					"Differences": reader.Array{reader.Integer(65), name("B"), name("uni0042"), reader.Integer(-3), name("x"), reader.Integer(300), name("y")}},
				"ToUnicode": w.Add(&reader.Stream{Dict: reader.Dict{}, Raw: []byte("beginbfchar <41> <03B1> endbfchar")})}
		},
		"program": func(w *reader.Writer) reader.Dict {
			desc := w.Add(reader.Dict{"Type": name("FontDescriptor"), "Flags": reader.Integer(4),
				"FontFile": w.Add(&reader.Stream{Dict: reader.Dict{}, Raw: []byte("program bytes")})})
			return reader.Dict{"Subtype": name("Type1"), "FontDescriptor": desc}
		},
		"composite": func(w *reader.Writer) reader.Dict {
			kid := reader.Dict{"Subtype": name("CIDFontType2"), "DW": reader.Integer(500),
				"W":              reader.Array{reader.Integer(1), reader.Array{reader.Integer(100), reader.Integer(200)}, reader.Integer(10), reader.Integer(20), reader.Integer(300), reader.Integer(0), reader.Integer(1 << 30), reader.Integer(7)},
				"CIDToGIDMap":    w.Add(&reader.Stream{Dict: reader.Dict{}, Raw: []byte{0, 1, 0, 2}}),
				"FontDescriptor": w.Add(reader.Dict{"Type": name("FontDescriptor"), "FontFile2": w.Add(&reader.Stream{Dict: reader.Dict{}, Raw: []byte("ttf")})})}
			return reader.Dict{"Subtype": name("Type0"), "Encoding": name("Identity-H"), "DescendantFonts": reader.Array{w.Add(kid)}}
		},
		"type3": func(w *reader.Writer) reader.Dict {
			return reader.Dict{"Subtype": name("Type3"),
				"FontMatrix": reader.Array{reader.Real(0.001), reader.Integer(0), reader.Integer(0), reader.Real(0.001), reader.Integer(0), reader.Integer(0)},
				"CharProcs":  reader.Dict{"a": w.Add(&reader.Stream{Dict: reader.Dict{}, Raw: []byte("0 0 d0")})},
				"Resources":  reader.Dict{},
				"FirstChar":  reader.Integer(97), "Widths": widthArray(500)}
		},
		"empty": func(w *reader.Writer) reader.Dict { return reader.Dict{} },
	}
}

// THE FONT ORACLE. A hostile font dictionary must cost what its FILE costs: the
// heap it allocates is at most fontK per byte of the document plus fontC, and
// the wall time at most fontNsPerByte per byte plus fontWall. A /W with a
// billion-wide run, a /Widths or /Differences that is long, a /CIDToGIDMap or
// a /ToUnicode that inflates: none may cost more than the bytes that carry them.
const (
	fontK         = 64
	fontC         = 16 << 20
	fontNsPerByte = 20_000
	fontWall      = time.Second
	fontBudget    = 4 << 20 // the decode budget a hostile document runs under
	fontBudgetK   = 8       // heap per budgeted byte: measured 5.1x at 32 MiB inflated
)

func hostileFonts() map[string]func(w *reader.Writer) reader.Dict {
	return map[string]func(w *reader.Writer) reader.Dict{
		"w runs": func(w *reader.Writer) reader.Dict {
			arr := reader.Array{}
			for i := 0; i < 20000; i++ {
				arr = append(arr, reader.Integer(0), reader.Integer(65535), reader.Integer(int64(i)))
			}
			kid := reader.Dict{"Subtype": reader.Name("CIDFontType2"), "W": arr}
			return reader.Dict{"Subtype": reader.Name("Type0"), "DescendantFonts": reader.Array{w.Add(kid)}}
		},
		"w lists": func(w *reader.Writer) reader.Dict {
			arr := reader.Array{}
			for i := 0; i < 20000; i++ {
				arr = append(arr, reader.Integer(int64(i*3)), widthArray(1, 2, 3))
			}
			kid := reader.Dict{"Subtype": reader.Name("CIDFontType2"), "W": arr}
			return reader.Dict{"Subtype": reader.Name("Type0"), "DescendantFonts": reader.Array{w.Add(kid)}}
		},
		"long widths": func(w *reader.Writer) reader.Dict {
			vs := make([]int, 100000)
			return reader.Dict{"Subtype": reader.Name("Type1"), "FirstChar": reader.Integer(0), "Widths": widthArray(vs...)}
		},
		"long differences": func(w *reader.Writer) reader.Dict {
			arr := reader.Array{}
			for i := 0; i < 50000; i++ {
				arr = append(arr, reader.Integer(int64(i%300)), reader.Name(fmt.Sprintf("g%d", i)))
			}
			return reader.Dict{"Subtype": reader.Name("Type1"), "Encoding": reader.Dict{"Differences": arr}}
		},
		"inflating cid map": func(w *reader.Writer) reader.Dict {
			kid := reader.Dict{"Subtype": reader.Name("CIDFontType2"),
				"CIDToGIDMap": flateStream(w, make([]byte, 32<<20))}
			return reader.Dict{"Subtype": reader.Name("Type0"), "DescendantFonts": reader.Array{w.Add(kid)}}
		},
	}
}

func fontCheck(t *testing.T, what string, build func(w *reader.Writer) reader.Dict) {
	t.Helper()
	w := reader.NewWriter("1.7")
	pagesRef := w.Reserve()
	fontRef := w.Add(build(w))
	page := w.Add(reader.Dict{"Type": reader.Name("Page"), "Parent": pagesRef,
		"MediaBox":  reader.Array{reader.Integer(0), reader.Integer(0), reader.Integer(10), reader.Integer(10)},
		"Resources": reader.Dict{"Font": reader.Dict{"F1": fontRef}}})
	w.Put(pagesRef, reader.Dict{"Type": reader.Name("Pages"), "Kids": reader.Array{page}, "Count": reader.Integer(1)})
	root := w.Add(reader.Dict{"Type": reader.Name("Catalog"), "Pages": pagesRef})
	file, err := w.Finish(reader.Dict{"Root": root})
	if err != nil {
		t.Fatal(err)
	}
	d, err := reader.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := d.Page(1)
	res, _ := d.GetDict(p, "Resources")
	fonts, _ := d.GetDict(res, "Font")
	dict, ok := d.GetDict(fonts, "F1")
	if !ok {
		t.Fatalf("%s: the font is not there", what)
	}
	// What a stream may inflate to is the document's decode budget, a stated
	// ceiling the caller sets; the heap bound adds it (times fontBudgetK, the
	// decoder's copies) to what the file's own bytes allow.
	d.SetDecodeBudget(reader.DecodeBudget{Limit: fontBudget})
	before := oracleHeapAllocs()
	start := time.Now()
	exerciseAPI(d, dict)
	wall := time.Since(start)
	allocated := int64(oracleHeapAllocs() - before)
	if limit := fontK*int64(len(file)) + fontC + fontBudgetK*fontBudget; allocated > limit {
		t.Errorf("%s (%d-byte file): allocated %d bytes, more than %d*file+%d = %d", what, len(file), allocated, fontK, int64(fontC), limit)
	}
	if limit := fontNsPerByte*time.Duration(len(file)) + fontWall; wall > limit {
		t.Errorf("%s (%d-byte file): took %v", what, len(file), wall)
	}
	if testing.Verbose() {
		t.Logf("%s: file %d B, allocated %d B (%.1fx), wall %v", what, len(file), allocated, float64(allocated)/float64(len(file)), wall)
	}
}

func TestOracleOnHostileFonts(t *testing.T) {
	for name, build := range hostileFonts() {
		fontCheck(t, name, build)
	}
}

// CIDToGID on both sides of its guard: an identifier the map holds, the first
// one past it, a negative one, and one whose doubling overflows 32 bits.
func TestCIDToGIDRefusesWhatTheMapDoesNotHold(t *testing.T) {
	f := &Font{cidToGID: []byte{0, 1, 0, 2, 9}}
	for _, c := range []struct {
		cid, gid int
		ok       bool
	}{{0, 1, true}, {1, 2, true}, {2, 0, false}, {-1, 0, false}, {1 << 30, 0, false}, {1<<31 - 1, 0, false}} {
		func() {
			// A missing guard is an index panic; report it as the failure it is.
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("CIDToGID(%d) panicked: %v", c.cid, r)
				}
			}()
			if gid, ok := f.CIDToGID(c.cid); gid != c.gid || ok != c.ok {
				t.Errorf("CIDToGID(%d) = %d, %v; want %d, %v", c.cid, gid, ok, c.gid, c.ok)
			}
		}()
	}
}
