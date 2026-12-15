package font

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gotero/internal/pdf/font/cff"
	"gotero/internal/pdf/font/sfnt"
)

type sysKey struct {
	ordering string
	serif    bool
}

var (
	sysMu    sync.Mutex
	sysFonts = map[sysKey]*sfnt.Font{}
	sysTried = map[sysKey]bool{}
	sysProgs = map[*sfnt.Font]program{}
)

func systemCandidates(ordering string, serif bool) []string {
	var names []string
	if p := os.Getenv("GOTERO_PDF_CJK_FONT"); p != "" {
		names = append(names, p)
	}
	mac := "/System/Library/Fonts/"
	sup := "/System/Library/Fonts/Supplemental/"
	switch ordering {
	case "Japan1":
		if serif {
			names = append(names, mac+"ヒラギノ明朝 ProN.ttc", sup+"Hiragino Mincho ProN.ttc")
		}
		names = append(names, mac+"ヒラギノ角ゴシック W3.ttc", mac+"Hiragino Sans W3.ttc", mac+"Hiragino Sans GB.ttc")
	case "Korea1":
		if serif {
			names = append(names, sup+"AppleMyungjo.ttf")
		}
		names = append(names, mac+"AppleSDGothicNeo.ttc", sup+"AppleGothic.ttf")
	case "CNS1":
		if serif {
			names = append(names, sup+"Songti.ttc")
		}
		names = append(names, mac+"STHeiti Light.ttc", mac+"Hiragino Sans GB.ttc")
	default:
		if serif {
			names = append(names, sup+"Songti.ttc")
		}
		names = append(names, mac+"STHeiti Light.ttc", mac+"Hiragino Sans GB.ttc", sup+"Songti.ttc")
	}
	linux := []string{
		"/usr/share/fonts/opentype/noto/NotoSerifCJK-Regular.ttc",
		"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/google-noto-cjk/NotoSansCJK-Regular.ttc",
		"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
		"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
		"/usr/share/fonts/truetype/arphic/uming.ttc",
	}
	if !serif {
		linux[0], linux[1] = linux[1], linux[0]
	}
	names = append(names, linux...)
	if win := os.Getenv("WINDIR"); win != "" {
		fd := filepath.Join(win, "Fonts")
		switch ordering {
		case "Japan1":
			names = append(names, filepath.Join(fd, "msgothic.ttc"), filepath.Join(fd, "YuGothR.ttc"))
		case "Korea1":
			names = append(names, filepath.Join(fd, "malgun.ttf"), filepath.Join(fd, "batang.ttc"))
		case "CNS1":
			names = append(names, filepath.Join(fd, "msjh.ttc"), filepath.Join(fd, "mingliu.ttc"))
		}
		names = append(names, filepath.Join(fd, "simsun.ttc"), filepath.Join(fd, "msyh.ttc"))
	}
	return names
}

var probe = map[string]rune{"Japan1": 'あ', "Korea1": '한', "CNS1": '們', "GB1": '们'}

func SystemCJK(ordering string, serif bool) *sfnt.Font {
	k := sysKey{ordering, serif}
	sysMu.Lock()
	defer sysMu.Unlock()
	if f, ok := sysFonts[k]; ok || sysTried[k] {
		return f
	}
	sysTried[k] = true
	want := probe[ordering]
	if want == 0 {
		want = '中'
	}
	var fallback *sfnt.Font
	for _, path := range systemCandidates(ordering, serif) {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		fonts, err := sfnt.ParseCollection(data)
		if err != nil {
			continue
		}
		pref := ""
		switch ordering {
		case "CNS1":
			pref = "TC"
		case "GB1", "":
			pref = "SC"
		}
		for _, f := range fonts {
			if _, ok := f.LookupRune(want); !ok {
				continue
			}
			if fallback == nil {
				fallback = f
			}
			if pref == "" || strings.Contains(f.FamilyName(), pref) || strings.Contains(f.PostScriptName(), pref) {
				sysFonts[k] = f
				return f
			}
		}
		if fallback != nil {
			break
		}
	}
	sysFonts[k] = fallback
	return fallback
}

func systemProgram(sf *sfnt.Font) program {
	if sf == nil {
		return nil
	}
	sysMu.Lock()
	if p, ok := sysProgs[sf]; ok {
		sysMu.Unlock()
		return p
	}
	sysMu.Unlock()

	var p program
	if sf.IsCFF() {
		if cf, err := cff.Parse(sf.CFF()); err == nil {
			p = &cffProg{f: cf}
		}
	}
	if p == nil {
		p = &sfntProg{f: sf, scale: 1 / float64(max(sf.UnitsPerEm(), 1))}
	}

	sysMu.Lock()
	sysProgs[sf] = p
	sysMu.Unlock()
	return p
}
