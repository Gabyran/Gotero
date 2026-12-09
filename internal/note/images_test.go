package note

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"
)

func testPNGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testJPEGBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testGIFBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewPaletted(image.Rect(0, 0, 2, 2), color.Palette{color.Black, color.White})
	var buf bytes.Buffer
	if err := gif.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func testWebPBytes() []byte {
	return []byte("RIFF\x18\x00\x00\x00WEBPVP8 \x0c\x00\x00\x00\x30\x01\x00\x9d\x01\x2a\x01\x00\x01\x00\x00\x00")
}

func TestExtractDataURIImagesSupportsAllAllowedFormatsAndKeepsNormalImages(t *testing.T) {
	pngBytes := testPNGBytes(t)
	jpgBytes := testJPEGBytes(t)
	webpBytes := testWebPBytes()
	gifBytes := testGIFBytes(t)

	html := `<div data-schema-version="9">` +
		`<p><img alt="p1" width="100" src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(pngBytes) + `"></p>` +
		`<p><img src="data:image/jpeg;base64,` + base64.StdEncoding.EncodeToString(jpgBytes) + `"></p>` +
		`<p><img src="data:image/webp;base64,` + base64.StdEncoding.EncodeToString(webpBytes) + `"></p>` +
		`<p><img src="data:image/gif;base64,` + base64.StdEncoding.EncodeToString(gifBytes) + `"></p>` +
		`<p><img alt="ext" src="https://example.com/photo.png"></p>` +
		`<p><img data-attachment-key="EXIST001" width="40" height="30"></p>` +
		`</div>`

	type savedCall struct {
		mime string
		data []byte
	}
	var calls []savedCall
	keys := []string{"KEYPNG01", "KEYJPG02", "KEYWBP03", "KEYGIF04"}

	gotHTML, gotKeys, err := ExtractDataURIImages(html, func(mimeType string, data []byte) (string, error) {
		idx := len(calls)
		calls = append(calls, savedCall{mime: mimeType, data: append([]byte(nil), data...)})
		return keys[idx], nil
	})
	if err != nil {
		t.Fatalf("ExtractDataURIImages error: %v", err)
	}
	if len(calls) != 4 {
		t.Fatalf("saved count = %d, want 4", len(calls))
	}
	if len(gotKeys) != 4 {
		t.Fatalf("keys = %v, want 4 keys", gotKeys)
	}
	wantMimes := []string{"image/png", "image/jpeg", "image/webp", "image/gif"}
	wantBytes := [][]byte{pngBytes, jpgBytes, webpBytes, gifBytes}
	for i := range calls {
		if calls[i].mime != wantMimes[i] {
			t.Errorf("call %d mime = %q, want %q", i, calls[i].mime, wantMimes[i])
		}
		if !bytes.Equal(calls[i].data, wantBytes[i]) {
			t.Errorf("call %d decoded bytes mismatch", i)
		}
		if gotKeys[i] != keys[i] {
			t.Errorf("key %d = %q, want %q", i, gotKeys[i], keys[i])
		}
	}
	if strings.Contains(gotHTML, "data:image/") {
		t.Fatalf("data URI still present in output HTML: %s", gotHTML)
	}
	for _, k := range keys {
		if !strings.Contains(gotHTML, `data-attachment-key="`+k+`"`) {
			t.Errorf("output HTML missing data-attachment-key %q: %s", k, gotHTML)
		}
	}
	if !strings.Contains(gotHTML, `src="https://example.com/photo.png"`) {
		t.Errorf("external image src was altered: %s", gotHTML)
	}
	if !strings.Contains(gotHTML, `data-attachment-key="EXIST001"`) {
		t.Errorf("existing attachment image was altered: %s", gotHTML)
	}
	if !strings.Contains(gotHTML, `alt="p1"`) || !strings.Contains(gotHTML, `width="100"`) {
		t.Errorf("img metadata attributes lost: %s", gotHTML)
	}
}

func TestExtractDataURIImagesRejectsOversizedOrInvalidBase64WithoutMutatingHTML(t *testing.T) {
	tooBig := bytes.Repeat([]byte{'X'}, (20<<20)+1)
	oversizedHTML := `<div data-schema-version="9"><p>keep me</p><img src="data:image/png;base64,` +
		base64.StdEncoding.EncodeToString(tooBig) + `"></div>`

	saveCalled := false
	gotHTML, gotKeys, err := ExtractDataURIImages(oversizedHTML, func(mimeType string, data []byte) (string, error) {
		saveCalled = true
		return "SHOULDNT", nil
	})
	if err == nil {
		t.Fatal("expected error for >20 MiB image, got nil")
	}
	if saveCalled {
		t.Fatal("save callback must not be called for oversized image")
	}
	if gotHTML != oversizedHTML || len(gotKeys) != 0 {
		t.Fatalf("oversized error altered result: gotKeys=%v htmlChanged=%v", gotKeys, gotHTML != oversizedHTML)
	}

	invalidHTML := `<div data-schema-version="9"><p>keep text</p><img src="data:image/png;base64,!!!invalid-base64!!!"></div>`
	gotHTML, gotKeys, err = ExtractDataURIImages(invalidHTML, func(mimeType string, data []byte) (string, error) {
		saveCalled = true
		return "SHOULDNT", nil
	})
	if err == nil {
		t.Fatal("expected error for invalid base64, got nil")
	}
	if saveCalled {
		t.Fatal("save callback must not be called for invalid base64")
	}
	if gotHTML != invalidHTML || len(gotKeys) != 0 {
		t.Fatalf("invalid base64 error altered result: gotKeys=%v htmlChanged=%v", gotKeys, gotHTML != invalidHTML)
	}

	emptyHTML := `<div data-schema-version="9"><img src="data:image/png;base64,"></div>`
	gotHTML, gotKeys, err = ExtractDataURIImages(emptyHTML, func(mimeType string, data []byte) (string, error) {
		saveCalled = true
		return "SHOULDNT", nil
	})
	if err == nil {
		t.Fatal("expected error for empty base64 payload, got nil")
	}
	if saveCalled {
		t.Fatal("save callback must not be called for empty base64")
	}
	if gotHTML != emptyHTML || len(gotKeys) != 0 {
		t.Fatalf("empty base64 error altered result: gotKeys=%v htmlChanged=%v", gotKeys, gotHTML != emptyHTML)
	}

	validB64 := base64.StdEncoding.EncodeToString(testPNGBytes(t))
	saveErrHTML := `<div data-schema-version="9"><img src="data:image/png;base64,` + validB64 + `"></div>`
	wantErr := errors.New("disk full")
	gotHTML, gotKeys, err = ExtractDataURIImages(saveErrHTML, func(mimeType string, data []byte) (string, error) {
		return "", wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("got err %v, want %v", err, wantErr)
	}
	if gotHTML != saveErrHTML || len(gotKeys) != 0 {
		t.Fatalf("save failure altered HTML or keys: %v", gotKeys)
	}
}

func TestResolveAttachmentImages(t *testing.T) {
	html := `<div data-schema-version="9">` +
		`<p><img data-attachment-key="KEYPNG01" width="120"></p>` +
		`<p><img data-attachment-key="MISSING1" alt="missing"></p>` +
		`<p><img src="https://example.com/a.jpg"></p>` +
		`</div>`

	resolved := ResolveAttachmentImages(html, func(key string) (string, bool) {
		if key == "KEYPNG01" {
			return "/tmp/gotero/storage/KEYPNG01/image.png", true
		}
		return "", false
	})

	doc, err := xhtml.Parse(strings.NewReader(resolved))
	if err != nil {
		t.Fatalf("invalid resolved HTML: %v", err)
	}
	var srcs []string
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && n.Data == "img" {
			var k, s string
			for _, a := range n.Attr {
				if a.Key == "data-attachment-key" {
					k = a.Val
				}
				if a.Key == "src" {
					s = a.Val
				}
			}
			srcs = append(srcs, k+"="+s)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	want := []string{
		"KEYPNG01=/tmp/gotero/storage/KEYPNG01/image.png",
		"MISSING1=",
		"=https://example.com/a.jpg",
	}
	if len(srcs) != len(want) {
		t.Fatalf("imgs = %v, want %v", srcs, want)
	}
	for i := range want {
		if srcs[i] != want[i] {
			t.Errorf("img[%d] = %q, want %q", i, srcs[i], want[i])
		}
	}
}
