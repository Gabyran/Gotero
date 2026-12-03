package filter_test

import (
	"bytes"
	"image"
	stdjpeg "image/jpeg"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"

	"gotero/internal/pdf/cos"
	"gotero/internal/pdf/filter/jpeg"
)

func dctFilter(d cos.Dict) bool {
	o := d["Filter"]
	switch f := o.(type) {
	case cos.Name:
		return strings.EqualFold(string(f), "DCTDecode")
	case cos.Array:
		if len(f) != 1 {
			return false
		}
		n, ok := cos.AsName(f[0])
		return ok && strings.EqualFold(string(n), "DCTDecode")
	}
	return false
}

func dctStreams(t *testing.T, path string) [][]byte {
	t.Helper()
	doc, err := cos.OpenFile(path, cos.Options{})
	if err != nil {
		t.Logf("%s: %v", path, err)
		return nil
	}
	defer doc.Close()
	var out [][]byte
	doc.ForEachObject(func(r cos.Ref) {
		o, err := doc.Get(r)
		if err != nil {
			return
		}
		s, ok := o.(*cos.Stream)
		if !ok {
			return
		}
		sub, _ := cos.AsName(doc.Resolve(s.Dict["Subtype"]))
		if sub != "Image" || !dctFilter(s.Dict) {
			return
		}
		data, err := doc.RawStreamData(s)
		if err != nil || len(data) < 4 {
			return
		}
		out = append(out, append([]byte(nil), data...))
	})
	sort.Slice(out, func(i, j int) bool { return len(out[i]) < len(out[j]) })
	return out
}

func pixEqual(a, b image.Image) bool {
	if a.Bounds() != b.Bounds() {
		return false
	}
	if reflect.ValueOf(a.ColorModel()).Pointer() != reflect.ValueOf(b.ColorModel()).Pointer() {
		return false
	}
	switch x := a.(type) {
	case *image.Gray:
		y, ok := b.(*image.Gray)
		return ok && x.Stride == y.Stride && bytes.Equal(x.Pix, y.Pix)
	case *image.YCbCr:
		y, ok := b.(*image.YCbCr)
		return ok && x.SubsampleRatio == y.SubsampleRatio && x.YStride == y.YStride &&
			x.CStride == y.CStride && bytes.Equal(x.Y, y.Y) && bytes.Equal(x.Cb, y.Cb) && bytes.Equal(x.Cr, y.Cr)
	case *image.CMYK:
		y, ok := b.(*image.CMYK)
		return ok && x.Stride == y.Stride && bytes.Equal(x.Pix, y.Pix)
	case *image.RGBA:
		y, ok := b.(*image.RGBA)
		return ok && x.Stride == y.Stride && bytes.Equal(x.Pix, y.Pix)
	}
	return false
}

func sameDecode(t *testing.T, label string, data []byte) bool {
	t.Helper()
	want, errWant := stdjpeg.Decode(bytes.NewReader(data))
	got, errGot := jpeg.Decode(bytes.NewReader(data))
	if (errWant == nil) != (errGot == nil) {
		t.Errorf("%s: std err=%v, local err=%v", label, errWant, errGot)
		return false
	}
	if errWant != nil {
		if errWant.Error() != errGot.Error() {
			t.Errorf("%s: std err=%q, local err=%q", label, errWant, errGot)
		}
		return false
	}
	if want.Bounds() != got.Bounds() {
		t.Errorf("%s: bounds %v vs %v", label, want.Bounds(), got.Bounds())
		return false
	}
	if !pixEqual(want, got) {
		t.Errorf("%s: pixels differ (%T %v vs %T %v, model %T vs %T)",
			label, want, want.Bounds(), got, got.Bounds(), want.ColorModel(), got.ColorModel())
		return false
	}
	return true
}

func testPDFs(t *testing.T) []string {
	t.Helper()
	dirs := []string{"..", "../zotero/testdata", "../../reader/testdata"}
	var out []string
	for _, dir := range dirs {
		names, err := filepath.Glob(filepath.Join(dir, "*.pdf"))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, names...)
	}
	sort.Strings(out)
	return out
}

func goJPEGs(t *testing.T) []string {
	t.Helper()
	dir := filepath.Join(runtime.GOROOT(), "src", "image", "testdata")
	var out []string
	for _, pat := range []string{"*.jpeg", "*.jpg"} {
		names, err := filepath.Glob(filepath.Join(dir, pat))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, names...)
	}
	if len(out) == 0 {
		t.Skip("no jpegs in GOROOT src/image/testdata")
	}
	sort.Strings(out)
	return out
}

func biggestGoJPEG(b *testing.B) []byte {
	dir := filepath.Join(runtime.GOROOT(), "src", "image", "testdata")
	names, err := filepath.Glob(filepath.Join(dir, "*.jpeg"))
	if err != nil || len(names) == 0 {
		b.Skip("no jpegs in GOROOT src/image/testdata")
	}
	sort.Slice(names, func(i, j int) bool {
		a, _ := os.Stat(names[i])
		c, _ := os.Stat(names[j])
		return a.Size() > c.Size()
	})
	data, err := os.ReadFile(names[0])
	if err != nil {
		b.Fatal(err)
	}
	b.Logf("%s (%d bytes)", filepath.Base(names[0]), len(data))
	return data
}
