package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"

	"gotero/internal/cite"
	"gotero/internal/connector"
	"gotero/internal/csl"
	"gotero/internal/mcpserver"
	"gotero/internal/ops"
	"gotero/internal/store"
	"gotero/internal/sync"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
	_ "gotero/internal/translate/native/all"
)

func (a *App) startParts() {
	if a.partsStarted {
		return
	}
	a.partsStarted = true
	tracef("startParts begin")
	a.startControlServer()
	tracef("startParts: startControlServer 返回")
	a.startTranslators()
	tracef("startParts: startTranslators 返回")
	a.startConnector()
	tracef("startParts: startConnector 返回")
	a.startCaptureServer()
	tracef("startParts: startCaptureServer 返回")
}

type translatorRegistry struct {
	repo func() *translate.Repo
}

func (r translatorRegistry) list() []connector.Translator {
	if r.repo == nil {
		return nil
	}
	repo := r.repo()
	if repo == nil {
		return nil
	}
	metas := repo.List()
	out := make([]connector.Translator, 0, len(metas))
	for _, raw := range metas {
		var t connector.Translator
		if err := json.Unmarshal(raw, &t); err != nil || t.TranslatorID == "" {
			continue
		}
		t.InRepository = true
		out = append(out, t)
	}
	return out
}

func (r translatorRegistry) All(context.Context) ([]connector.Translator, error) {
	return r.list(), nil
}

func (r translatorRegistry) WebTranslators(ctx context.Context, url string) ([]connector.Translator, error) {
	all := r.list()
	out := make([]connector.Translator, 0, len(all))
	for _, t := range all {
		target := "," + strings.ToLower(t.Target) + ","
		if strings.Contains(target, ",g,") || strings.Contains(target, ",all,") {
			out = append(out, t)
		}
	}
	return out, nil
}

func (r translatorRegistry) Get(ctx context.Context, id string) (connector.Translator, error) {
	for _, t := range r.list() {
		if t.TranslatorID == id {
			return t, nil
		}
	}
	return connector.Translator{}, connector.ErrNotFound
}

func (r translatorRegistry) Code(ctx context.Context, id string) (string, error) {
	if r.repo == nil {
		return "", connector.ErrNotFound
	}
	repo := r.repo()
	if repo == nil {
		return "", connector.ErrNotFound
	}
	return repo.Code(id)
}

func (r translatorRegistry) Hashes(context.Context) (string, string, error) {
	all := r.list()
	parts := make([]string, 0, len(all))
	for _, t := range all {
		parts = append(parts, t.TranslatorID+"-"+t.LastUpdated)
	}
	return strings.Join(parts, ","), strings.Join(parts, ","), nil
}

func (a *App) newMCPHandler() http.Handler {
	return mcpserver.NewOpsHandler(
		a.opsRegistry(),
		mcpserver.LocalOpsExecutor(a.opsRegistry(), a.opsEnv),
		func(acc ops.Access) bool {
			if acc == ops.AccessRead {
				return true
			}
			st := a.currentStore()
			return st != nil && st.PrefBool(prefMCPWriteEnabled, false)
		},
	)
}

func (a *App) connectorStyleRegistry() *connector.StyleRegistry {
	reg := connector.NewStyleRegistry(connector.NewHTTPStyleFetcher(cite.DefaultStyleRepoRawBaseURL, nil))
	reg.SetStore(a.st)
	return reg
}

func (a *App) connectorConfig(port int, ephemeral bool) connector.Config {
	return connector.Config{
		Port:        port,
		Ephemeral:   ephemeral,
		Version:     "10.0.7",
		Store:       fullTextStore{Store: a.st, app: a},
		Prefs:       a.st,
		Selection:   a.newConnectorSelection(),
		Translators: translatorRegistry{repo: a.translatorRepo},
		Importer:    a,
		Styles:      a.connectorStyleRegistry(),
		MCP:         a.newMCPHandler(),
		Word:        a.wordCommand,
	}
}

func (a *App) startConnector() {
	srv, err := connector.New(a.connectorConfig(connector.DefaultPort, false))
	if err != nil {
		a.setStatus("本地连接服务出错：" + err.Error())
		return
	}
	a.conn = srv
	if err := srv.Start(); err != nil {
		msg := "未启动：" + err.Error()
		if connector.IsPortInUse(err) {
			msg = fmt.Sprintf("未启动：端口 %d 已被占用（可能已打开 Zotero），浏览器扩展请求会发给该进程", connector.DefaultPort)
		}
		log.Print(msg)
		a.setConnMsg(msg)
		a.setStatus(msg)
		return
	}
	a.setConnMsg("已监听 http://" + srv.Addr())
}

func (a *App) stopParts() {
	a.stopControlServer()
	if a.conn != nil {
		_ = a.conn.Close()
	}
	a.stopCaptureServer()
}

func (a *App) Import(ctx context.Context, data string) ([]connector.ItemData, error) {
	svc, err := a.translateService(ctx)
	if err != nil {
		return nil, err
	}
	res, err := svc.ImportString(ctx, data, translate.ImportOptions{})
	if err != nil {
		return nil, err
	}
	return toConnectorItems(res.Items)
}

func toConnectorItems(items []translate.Item) ([]connector.ItemData, error) {
	out := make([]connector.ItemData, 0, len(items))
	for _, item := range items {
		raw, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		var data connector.ItemData
		if err := json.Unmarshal(raw, &data); err != nil {
			return nil, err
		}
		out = append(out, data)
	}
	return out, nil
}

func (a *App) saveTranslated(ctx context.Context, items []translate.Item) (int, error) {
	return a.saveTranslatedInto(ctx, items, "")
}

func (a *App) translateService(ctx context.Context) (*translate.Service, error) {
	a.transMu.Lock()
	defer a.transMu.Unlock()
	if a.transSvc == nil {
		a.transSvc = native.NewService(nil)
	}
	return a.transSvc, nil
}

func (a *App) citeRuntime() (*cite.Service, error) {
	a.citeMu.Lock()
	defer a.citeMu.Unlock()
	if a.citeSvc == nil {
		svc := cite.NewService(cite.NewStyleManager(a.st), cite.EmbeddedLocales{}, csl.New())
		svc.OmitVariables = a.hiddenCiteFields
		a.citeSvc = svc
		if err := a.seedStyles(); err != nil {
			a.citeSvc = nil
			return nil, err
		}
	}
	return a.citeSvc, nil
}

func (a *App) seedStyles() error {
	return a.installBundledStyles()
}

func (a *App) defaultStyleID(ctx context.Context) string {
	return a.st.Pref("cite.style", "")
}

func (a *App) pickStyle(ctx context.Context) (string, error) {
	id := a.defaultStyleID(ctx)
	if id != "" {
		return id, nil
	}
	styles, err := a.st.List(ctx)
	if err != nil || len(styles) == 0 {
		return "", fmt.Errorf("没有装样式")
	}
	return styles[0].ID, nil
}

var _ = store.CollAll
var _ = sync.DefaultBaseURL

func (a *App) ctx() context.Context { return context.Background() }

func (a *App) setConnMsg(msg string) {
	a.syncUI(func() { a.sig().connMsg.Set(msg) })
}
