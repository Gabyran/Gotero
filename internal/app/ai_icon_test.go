package app

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/aichat"
	"gotero/internal/aiicons"
)

func aiTestPNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func aiIconTestApp(t *testing.T) (*App, *ui.Tester, func()) {
	a, tt := aiSettingsApp(t)
	t.Cleanup(func() { aiicons.SetDir(""); aiFetchFavicon = aiicons.FaviconFor })
	a.st.SetPref(aichat.PrefProviders, aichat.EncodeProviders([]aichat.Provider{{ID: "p", Name: "Packyapi", BaseURL: "https://www.packyapi.com/v1", Key: "k", Models: []string{"gpt-5.4"}}}))
	a.prefsChanged()
	tt.Frame()
	if err := tt.Click("Packyapi"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	return a, tt, func() {
		for i := 0; i < 100 && a.aiState().form.iconBusy.Peek(); i++ {
			drainV1UI(a)
			tt.Frame()
			if !a.aiState().form.iconBusy.Peek() {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		tt.Frame()
	}
}

func TestAIIconFromWebsiteIsSavedWithService(t *testing.T) {
	a, _, frame := aiIconTestApp(t)
	var asked string
	aiFetchFavicon = func(_ context.Context, base string) (string, error) {
		asked = base
		return aiicons.Store(aiTestPNG(t))
	}
	a.aiFetchIcon(false)
	frame()
	if asked != "https://www.packyapi.com/v1" {
		t.Fatalf("asked %q", asked)
	}
	ps := a.aiProviders()
	if len(ps) != 1 || !aiicons.IsCustom(ps[0].Icon) {
		t.Fatalf("icon not saved: %+v", ps)
	}
	if got := aiGroupIcon(ps[0]); got != "" && got != ps[0].Icon {
		t.Fatalf("group icon %q", got)
	}
	name := strings.TrimPrefix(ps[0].Icon, aiicons.FilePrefix)
	if _, err := os.Stat(filepath.Join(a.dir, "ai-icons", name)); err != nil {
		t.Fatalf("not in data dir: %v", err)
	}
}

func TestAIIconFallsBackToUpload(t *testing.T) {
	a, tt, frame := aiIconTestApp(t)
	aiFetchFavicon = func(context.Context, string) (string, error) { return "", aiicons.ErrNotFound }
	a.aiFetchIcon(false)
	frame()
	if want := "在 www.packyapi.com 上没找到图标，上传一张吧"; a.aiState().form.iconMsg.Peek() != want {
		t.Fatalf("msg %q", a.aiState().form.iconMsg.Peek())
	}
	src := filepath.Join(t.TempDir(), "logo.png")
	os.WriteFile(src, aiTestPNG(t), 0o644)
	a.imp.openDlg = func(o mygo.OpenDialogOptions) ([]string, error) { return []string{src}, nil }
	a.aiUploadIcon()
	frame()
	if ps := a.aiProviders(); !aiicons.IsCustom(ps[0].Icon) || a.aiState().form.iconMsg.Peek() != "" {
		t.Fatalf("upload not saved: %+v %q", ps, a.aiState().form.iconMsg.Peek())
	}
	big := filepath.Join(t.TempDir(), "big.png")
	os.WriteFile(big, make([]byte, aiicons.MaxIcon+1), 0o644)
	a.imp.openDlg = func(o mygo.OpenDialogOptions) ([]string, error) { return []string{big}, nil }
	a.aiUploadIcon()
	if a.aiState().form.iconMsg.Peek() != "图片超过 1 MB，换张小点的" {
		t.Fatalf("big msg %q", a.aiState().form.iconMsg.Peek())
	}
	if err := tt.Click("用默认"); err != nil {
		t.Fatal(err)
	}
	frame()
	if ps := a.aiProviders(); ps[0].Icon != "" {
		t.Fatalf("reset not saved: %q", ps[0].Icon)
	}
}

func TestAIIconLocalServiceAsksForUpload(t *testing.T) {
	a, _, frame := aiIconTestApp(t)
	a.aiState().form.base.Set("http://127.0.0.1:11434/v1")
	a.aiFetchIcon(false)
	frame()
	if a.aiState().form.iconMsg.Peek() != "本机或局域网的服务抓不到图标，上传一张吧" {
		t.Fatalf("msg %q", a.aiState().form.iconMsg.Peek())
	}
}
