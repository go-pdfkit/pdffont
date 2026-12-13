package pdffont

import (
	"testing"

	"github.com/go-pdfkit/reader"
)

// A /W array whose every second element is the SAME indirect list: pairs x
// len(list) iterations for a file that holds the list once. The visits are
// bounded per array, whatever the file names.
func TestR16RWSharedListIsQuadratic(t *testing.T) {
	const n = 4000 // 16 million visits uncapped
	w := reader.NewWriter("1.7")
	pagesRef := w.Reserve()
	list := make(reader.Array, n)
	for i := range list {
		list[i] = reader.Integer(5)
	}
	shared := w.Add(list)
	arr := make(reader.Array, 0, 2*n)
	for range n {
		arr = append(arr, reader.Integer(0), shared)
	}
	kid := w.Add(reader.Dict{"Type": reader.Name("Font"), "Subtype": reader.Name("CIDFontType2"), "W": arr})
	font := w.Add(reader.Dict{"Type": reader.Name("Font"), "Subtype": reader.Name("Type0"),
		"DescendantFonts": reader.Array{kid}})
	page := w.Add(reader.Dict{"Type": reader.Name("Page"), "Parent": pagesRef,
		"Resources": reader.Dict{"Font": reader.Dict{"F1": font}}})
	w.Put(pagesRef, reader.Dict{"Type": reader.Name("Pages"), "Kids": reader.Array{page}, "Count": reader.Integer(1)})
	out, err := w.Finish(reader.Dict{"Root": w.Add(reader.Dict{"Type": reader.Name("Catalog"), "Pages": pagesRef})})
	if err != nil {
		t.Fatal(err)
	}
	d, err := reader.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	obj, err := d.Resolve(font)
	if err != nil {
		t.Fatal(err)
	}
	dict, ok := reader.ToDict(obj)
	if !ok {
		t.Fatal("no font")
	}
	before := cidWidthVisits.Load()
	f := Read(d, dict)
	if got := cidWidthVisits.Load() - before; got > maxWidthWork {
		t.Errorf("a /W array of %d entries made the reader visit %d list entries, over %d", len(arr), got, maxWidthWork)
	}
	if f.Width(0) == 0 {
		t.Error("the widths before the cap are kept")
	}
}
