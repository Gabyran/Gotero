package aiicons

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

const FilePrefix = "file:"

const MaxIcon = 1 << 20

var (
	ErrEmpty    = errors.New("empty picture")
	ErrTooBig   = errors.New("picture over 1 MB")
	ErrNotImage = errors.New("not a picture Gotero can show")
	ErrNoDir    = errors.New("icon folder not set")
)

var (
	dir       string
	fileCache = map[string]ui.ImageSource{}
	iconName  = regexp.MustCompile(`^[0-9a-f]{16}\.(png|jpg|gif|webp|svg)$`)
)

func SetDir(d string) {
	mu.Lock()
	dir = d
	fileCache = map[string]ui.ImageSource{}
	mu.Unlock()
}

func Dir() string {
	mu.Lock()
	defer mu.Unlock()
	return dir
}

func IsCustom(name string) bool { return strings.HasPrefix(name, FilePrefix) }

func Source(name string) ui.ImageSource {
	file, ok := strings.CutPrefix(name, FilePrefix)
	if !ok {
		if s := Get(name); s != nil {
			return s
		}
		return nil
	}
	if !iconName.MatchString(file) {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	if s, ok := fileCache[file]; ok {
		return s
	}
	var src ui.ImageSource
	if dir != "" {
		if b, err := os.ReadFile(filepath.Join(dir, file)); err == nil {
			if s, err := ui.DecodeImage(b); err == nil {
				src = s
			}
		}
	}
	fileCache[file] = src
	return src
}

func Store(data []byte) (string, error) {
	if len(data) == 0 {
		return "", ErrEmpty
	}
	if len(data) > MaxIcon {
		return "", ErrTooBig
	}
	ext := imageExt(data)
	if ext == "ico" {
		b, err := icoToPNG(data)
		if err != nil {
			return "", ErrNotImage
		}
		data, ext = b, "png"
	}
	if ext == "" {
		return "", ErrNotImage
	}
	if _, err := ui.DecodeImage(data); err != nil {
		return "", ErrNotImage
	}
	d := Dir()
	if d == "" {
		return "", ErrNoDir
	}
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:8]) + "." + ext
	if err := os.MkdirAll(d, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(d, name), data, 0o644); err != nil {
		return "", err
	}
	return FilePrefix + name, nil
}

func StoreFile(path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if st.Size() > MaxIcon {
		return "", ErrTooBig
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return Store(b)
}

func Prune(used []string) {
	d := Dir()
	if d == "" {
		return
	}
	keep := map[string]bool{}
	for _, u := range used {
		if f, ok := strings.CutPrefix(u, FilePrefix); ok {
			keep[f] = true
		}
	}
	es, _ := os.ReadDir(d)
	for _, e := range es {
		if !iconName.MatchString(e.Name()) || keep[e.Name()] {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > time.Hour {
			os.Remove(filepath.Join(d, e.Name()))
		}
	}
}

func imageExt(b []byte) string {
	switch http.DetectContentType(b) {
	case "image/png":
		return "png"
	case "image/jpeg":
		return "jpg"
	case "image/gif":
		return "gif"
	case "image/webp":
		return "webp"
	case "image/x-icon", "image/vnd.microsoft.icon":
		return "ico"
	}
	if bytes.Contains(bytes.ToLower(b[:min(len(b), 1024)]), []byte("<svg")) {
		return "svg"
	}
	return ""
}

var pngSig = []byte("\x89PNG\r\n\x1a\n")

func icoToPNG(b []byte) ([]byte, error) {
	if len(b) < 6 || binary.LittleEndian.Uint16(b[2:]) != 1 {
		return nil, ErrNotImage
	}
	n := int(binary.LittleEndian.Uint16(b[4:]))
	best, bestW := -1, -1
	bestPNG := false
	for i := 0; i < n; i++ {
		e := 6 + 16*i
		if e+16 > len(b) {
			break
		}
		w := int(b[e])
		if w == 0 {
			w = 256
		}
		size := int(binary.LittleEndian.Uint32(b[e+8:]))
		off := int(binary.LittleEndian.Uint32(b[e+12:]))
		if off < 0 || size <= 0 || off+size > len(b) {
			continue
		}
		isPNG := bytes.HasPrefix(b[off:], pngSig)
		if !isPNG && binary.LittleEndian.Uint16(b[e+6:]) != 32 && !dib32(b[off:off+size]) {
			continue
		}
		if w > bestW || (w == bestW && isPNG && !bestPNG) {
			best, bestW, bestPNG = i, w, isPNG
		}
	}
	if best < 0 {
		return nil, ErrNotImage
	}
	e := 6 + 16*best
	size := int(binary.LittleEndian.Uint32(b[e+8:]))
	off := int(binary.LittleEndian.Uint32(b[e+12:]))
	data := b[off : off+size]
	if bestPNG {
		return data, nil
	}
	img, err := decodeDIB32(data)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func dib32(d []byte) bool {
	return len(d) >= 40 && binary.LittleEndian.Uint16(d[14:]) == 32
}

func decodeDIB32(d []byte) (image.Image, error) {
	if !dib32(d) {
		return nil, ErrNotImage
	}
	hdr := int(binary.LittleEndian.Uint32(d[0:]))
	w := int(int32(binary.LittleEndian.Uint32(d[4:])))
	h := int(int32(binary.LittleEndian.Uint32(d[8:]))) / 2
	if w <= 0 || h <= 0 || w > 1024 || h > 1024 || hdr < 40 || hdr+w*h*4 > len(d) {
		return nil, ErrNotImage
	}
	px := d[hdr:]
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	anyAlpha := false
	for i := 3; i < w*h*4; i += 4 {
		if px[i] != 0 {
			anyAlpha = true
			break
		}
	}
	for y := 0; y < h; y++ {
		row := px[(h-1-y)*w*4:]
		for x := 0; x < w; x++ {
			p := row[x*4:]
			a := p[3]
			if !anyAlpha {
				a = 0xff
			}
			img.SetNRGBA(x, y, color.NRGBA{R: p[2], G: p[1], B: p[0], A: a})
		}
	}
	return img, nil
}
