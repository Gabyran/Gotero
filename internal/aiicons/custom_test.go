package aiicons

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func testPNG(t *testing.T, w int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, w))
	img.SetNRGBA(1, 1, color.NRGBA{R: 200, A: 255})
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func useDir(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "ai-icons")
	SetDir(d)
	t.Cleanup(func() { SetDir("") })
	return d
}

func TestStoreKeepsPictureOnceAndShowsIt(t *testing.T) {
	d := useDir(t)
	p := testPNG(t, 8)
	a, err := Store(p)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Store(p)
	if a != b || !IsCustom(a) || !strings.HasSuffix(a, ".png") {
		t.Fatalf("got %q and %q", a, b)
	}
	if es, _ := os.ReadDir(d); len(es) != 1 {
		t.Fatalf("%d files stored", len(es))
	}
	if Source(a) == nil {
		t.Fatal("stored icon does not decode")
	}
	if Source(FilePrefix+"../../etc/passwd") != nil {
		t.Fatal("a name outside the folder resolved")
	}
}

func TestStoreRefusesWhatItCannotShow(t *testing.T) {
	useDir(t)
	if _, err := Store(nil); !errors.Is(err, ErrEmpty) {
		t.Errorf("empty: %v", err)
	}
	if _, err := Store([]byte("<html>hi</html>")); !errors.Is(err, ErrNotImage) {
		t.Errorf("html: %v", err)
	}
	if _, err := Store(append(testPNG(t, 2), make([]byte, MaxIcon)...)); !errors.Is(err, ErrTooBig) {
		t.Errorf("big: %v", err)
	}
	SetDir("")
	if _, err := Store(testPNG(t, 2)); !errors.Is(err, ErrNoDir) {
		t.Errorf("no dir: %v", err)
	}
}

func ico(entries ...[]byte) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, [3]uint16{0, 1, uint16(len(entries))})
	off := 6 + 16*len(entries)
	for i, e := range entries {
		w := byte(16 * (i + 1))
		bpp := uint16(32)
		b.Write([]byte{w, w, 0, 0})
		binary.Write(&b, binary.LittleEndian, uint16(1))
		binary.Write(&b, binary.LittleEndian, bpp)
		binary.Write(&b, binary.LittleEndian, uint32(len(e)))
		binary.Write(&b, binary.LittleEndian, uint32(off))
		off += len(e)
	}
	for _, e := range entries {
		b.Write(e)
	}
	return b.Bytes()
}

func dib(w int) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, uint32(40))
	binary.Write(&b, binary.LittleEndian, int32(w))
	binary.Write(&b, binary.LittleEndian, int32(2*w))
	binary.Write(&b, binary.LittleEndian, uint16(1))
	binary.Write(&b, binary.LittleEndian, uint16(32))
	b.Write(make([]byte, 24))
	for i := 0; i < w*w; i++ {
		b.Write([]byte{10, 20, 30, 255})
	}
	b.Write(make([]byte, w*w/8+w))
	return b.Bytes()
}

func TestStoreTurnsICOIntoPNG(t *testing.T) {
	useDir(t)
	for name, data := range map[string][]byte{
		"png inside": ico(dib(16), testPNG(t, 32)),
		"bitmap":     ico(dib(16)),
	} {
		got, err := Store(data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !strings.HasSuffix(got, ".png") || Source(got) == nil {
			t.Errorf("%s: stored as %q", name, got)
		}
	}
}

func TestFaviconSites(t *testing.T) {
	got, err := faviconSites("https://api.deepseek.com/v1")
	if err != nil || !reflect.DeepEqual(got, []string{"https://api.deepseek.com", "https://deepseek.com"}) {
		t.Fatalf("got %v %v", got, err)
	}
	got, _ = faviconSites("chatapi.nloli.xyz:8443/v1")
	if !reflect.DeepEqual(got, []string{"https://chatapi.nloli.xyz:8443", "https://chatapi.nloli.xyz", "https://nloli.xyz"}) {
		t.Fatalf("got %v", got)
	}
	for _, base := range []string{"http://127.0.0.1:11434/v1", "http://localhost:1234", "http://192.168.1.5/v1", "http://box.local/v1"} {
		if _, err := faviconSites(base); !errors.Is(err, ErrLocal) {
			t.Errorf("%s: %v", base, err)
		}
	}
	if _, err := faviconSites(""); !errors.Is(err, ErrNoBase) {
		t.Errorf("empty: %v", err)
	}
}

func TestFaviconPrefersPageIconsThenFaviconICO(t *testing.T) {
	useDir(t)
	icon := testPNG(t, 16)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Write([]byte(`<html><head><link rel="shortcut icon" href="/static/i.png"></head><body><link rel=icon href=/nope.png>`))
		case "/static/i.png":
			w.Write(icon)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	pass := func(s string) (string, error) { return s, nil }
	got, err := favicon(context.Background(), srv.Client(), []string{srv.URL}, pass)
	if err != nil || Source(got) == nil {
		t.Fatalf("got %q %v", got, err)
	}

	bare := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			w.Write(ico(testPNG(t, 16)))
			return
		}
		http.NotFound(w, r)
	}))
	defer bare.Close()
	if got, err := favicon(context.Background(), bare.Client(), []string{bare.URL}, pass); err != nil || Source(got) == nil {
		t.Fatalf("favicon.ico: %q %v", got, err)
	}

	none := httptest.NewTLSServer(http.NotFoundHandler())
	defer none.Close()
	if _, err := favicon(context.Background(), none.Client(), []string{none.URL}, pass); !errors.Is(err, ErrNotFound) {
		t.Fatalf("none: %v", err)
	}
}

func TestGuardClientRefusesLocalHosts(t *testing.T) {
	useDir(t)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(testPNG(t, 4))
	}))
	defer srv.Close()
	c := guardClient()
	c.Transport.(*http.Transport).TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	c.Transport.(*http.Transport).Proxy = nil
	if _, err := fetchIcon(context.Background(), c, srv.URL+"/i.png"); err == nil || !strings.Contains(err.Error(), "not public") {
		t.Fatalf("local fetch not refused: %v", err)
	}
	if _, err := iconURL("http://example.com/i.png"); err == nil {
		t.Fatal("plain http accepted")
	}
}
