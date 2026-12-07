// WP-4c 的跨 WP 占位存根（由 PRD-0011 WP-1b 自动扩展）。
// WP-4c 将所属文件迁至 MyGo 1.0 并移除 //go:build mygo_v0_pending 时，整个删掉本文件。

package app

import (
	"context"
	"github.com/egoist/mygo"
	"gotero/internal/connector"
	"gotero/internal/extbundle"
	"gotero/internal/wordint"
	"sync"
)

const installBrowserChrome = 0
const prefCapturePairedClients = "capture.pairedClients"

type captureExtState struct {
	mu                 sync.Mutex
	installBrowser     int
	installBaseClients int
	extSource          *extbundle.Source
	activePair         *connector.PairingChallenge
	refreshPending     bool
	refreshKeepKey     string
	refreshCount       int
}

type captureServerOptions struct{}

type persistedCaptureClient struct{}

type wordHost struct{}

type wordLibrary struct{}

type wordRenderer struct{}

func wordDlgHeader(_p1 string) {}

func (_r *App) captureExtPane() {}

func (_r *App) captureInstallWizardView() {}

func (_r *App) capturePairDialogView() {}

func (_r *App) captureServer() (_r0 *connector.CaptureServer) { return }

func (_r *App) captureState() (_r0 *captureExtState) { return }

func (_r *App) onCaptureItemsSaved(_p0 []connector.Item) {}

func (_r *App) openCaptureInstallWizard() {}

func (_r *App) settingsWordPluginRow(_p1 string) {}

func (_r *App) startCaptureServer() {}

func (_r *App) startCaptureServerWith(_p0 captureServerOptions) {}

func (_r *App) stopCaptureServer() {}

func (_r *App) stopWord() {}

func (_r *App) wordCommand(_p0 string, _p1 string, _p2 string, _p3 string) {}

func (_r *App) wordDlgWindow(_p0 string, _p1 int, _p2 int, _p3 func()) (_r0 *mygo.Window) { return }

func (_r *wordLibrary) ItemByID(_p0 context.Context, _p1 int64) (_r0 *wordint.Item, _r1 error) {
	return
}

func (_r *wordRenderer) Render(_p0 context.Context, _p1 wordint.RenderRequest) (_r0 *wordint.RenderResult, _r1 error) {
	return
}
