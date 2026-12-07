package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/extbundle"
	"gotero/internal/webcapture"
)

const prefCapturePairedClients = "capture.pairedClients"

type captureServerOptions struct {
	ephemeral   bool
	port        int
	capturer    connector.WebCapturer
	onPairStart func(connector.PairingChallenge)
}

type captureExtState struct {
	mu                 sync.Mutex
	srv                *connector.CaptureServer
	statusMsg          string
	listenErr          string
	portConflict       bool
	ephemeral          bool
	capturer           connector.WebCapturer
	pairWin            *mygo.Window
	installWin         *mygo.Window
	installBrowser     int
	installErr         string
	installBaseClients int
	extSource          *extbundle.Source
	activePair         *connector.PairingChallenge
	pairErr            string
	extMsg             string
	onPairStart        func(connector.PairingChallenge)
	refreshPending     bool
	refreshKeepKey     string
	refreshCount       int
	refreshFirstTitle  string
}

type captureStatusSnapshot struct {
	running      bool
	addr         string
	statusMsg    string
	listenErr    string
	portConflict bool
	extMsg       string
}

var (
	captureExtMapMu sync.Mutex
	captureExtMap   = map[*App]*captureExtState{}
	captureRevMap   = map[*App]*ui.Signal[int]{}
)

func (a *App) captureRev() *ui.Signal[int] {
	captureExtMapMu.Lock()
	defer captureExtMapMu.Unlock()
	rev := captureRevMap[a]
	if rev == nil {
		rev = ui.NewSignal(0)
		captureRevMap[a] = rev
	}
	return rev
}

func (a *App) captureChanged() {
	a.syncUI(func() { bumpRev(a.captureRev()) })
}

func (a *App) captureState() *captureExtState {
	captureExtMapMu.Lock()
	defer captureExtMapMu.Unlock()
	if st, ok := captureExtMap[a]; ok {
		return st
	}
	st := &captureExtState{}
	captureExtMap[a] = st
	return st
}

func (a *App) existingCaptureState() *captureExtState {
	captureExtMapMu.Lock()
	defer captureExtMapMu.Unlock()
	return captureExtMap[a]
}

func (a *App) deleteCaptureState() *captureExtState {
	captureExtMapMu.Lock()
	defer captureExtMapMu.Unlock()
	st := captureExtMap[a]
	delete(captureExtMap, a)
	return st
}

func (a *App) captureServer() *connector.CaptureServer {
	st := a.existingCaptureState()
	if st == nil {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.srv
}

func (a *App) captureStatus() captureStatusSnapshot {
	st := a.existingCaptureState()
	if st == nil {
		return captureStatusSnapshot{
			addr:      fmt.Sprintf("127.0.0.1:%d", connector.CaptureDefaultPort),
			statusMsg: trf("未启动（默认监听 127.0.0.1:%d）", connector.CaptureDefaultPort),
		}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	snap := captureStatusSnapshot{
		running:      st.srv != nil && st.listenErr == "",
		statusMsg:    st.statusMsg,
		listenErr:    st.listenErr,
		portConflict: st.portConflict,
		extMsg:       st.extMsg,
	}
	if st.srv != nil {
		snap.addr = st.srv.Addr()
	} else {
		snap.addr = fmt.Sprintf("127.0.0.1:%d", connector.CaptureDefaultPort)
	}
	if snap.statusMsg == "" {
		snap.statusMsg = trf("未启动（默认监听 127.0.0.1:%d）", connector.CaptureDefaultPort)
	}
	return snap
}

type persistedCaptureClient struct {
	TokenHash  string    `json:"tokenHash"`
	ClientID   string    `json:"clientID"`
	ClientName string    `json:"clientName"`
	Browser    string    `json:"browser,omitempty"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt,omitempty"`
}

type prefCaptureTokenStore struct {
	mu  sync.Mutex
	app *App
}

func newPrefCaptureTokenStore(a *App) *prefCaptureTokenStore {
	return &prefCaptureTokenStore{app: a}
}

func (s *prefCaptureTokenStore) loadLocked() ([]persistedCaptureClient, error) {
	if s.app == nil || s.app.st == nil {
		return nil, errors.New("app store unavailable")
	}
	raw := strings.TrimSpace(s.app.st.Pref(prefCapturePairedClients, ""))
	if raw == "" {
		return nil, nil
	}
	var list []persistedCaptureClient
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, err
	}
	return list, nil
}

func (s *prefCaptureTokenStore) saveLocked(list []persistedCaptureClient) error {
	if s.app == nil || s.app.st == nil {
		return errors.New("app store unavailable")
	}
	sort.Slice(list, func(i, j int) bool {
		if !list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].CreatedAt.Before(list[j].CreatedAt)
		}
		return list[i].ClientID < list[j].ClientID
	})
	raw, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return s.app.st.SetPref(prefCapturePairedClients, string(raw))
}

func (s *prefCaptureTokenStore) ListTokens(context.Context) ([]connector.PairedClient, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked()
	if err != nil {
		return nil, err
	}
	out := make([]connector.PairedClient, 0, len(list))
	for _, p := range list {
		out = append(out, connector.PairedClient{
			ID:         p.ClientID,
			Name:       p.ClientName,
			Browser:    p.Browser,
			TokenHash:  p.TokenHash,
			CreatedAt:  p.CreatedAt,
			LastUsedAt: p.LastUsedAt,
		})
	}
	return out, nil
}

func (s *prefCaptureTokenStore) SaveToken(_ context.Context, client connector.PairedClient) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked()
	if err != nil {
		// Recover cleanly if stored pref was malformed.
		list = nil
	}
	entry := persistedCaptureClient{
		TokenHash:  client.TokenHash,
		ClientID:   client.ID,
		ClientName: client.Name,
		Browser:    client.Browser,
		CreatedAt:  client.CreatedAt,
		LastUsedAt: client.LastUsedAt,
	}
	replaced := false
	for i := range list {
		if list[i].ClientID == client.ID {
			list[i] = entry
			replaced = true
			break
		}
	}
	if !replaced {
		list = append(list, entry)
	}
	return s.saveLocked(list)
}

func (s *prefCaptureTokenStore) DeleteToken(_ context.Context, clientID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked()
	if err != nil {
		return err
	}
	idx := -1
	for i := range list {
		if list[i].ClientID == clientID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return connector.ErrNotFound
	}
	list = append(list[:idx], list[idx+1:]...)
	return s.saveLocked(list)
}

type captureNotifyStore struct {
	fullTextStore
	app *App
}

func (s captureNotifyStore) SaveItems(ctx context.Context, libraryID int, datas []connector.ItemData) ([]connector.Item, error) {
	saved, err := s.fullTextStore.SaveItems(ctx, libraryID, datas)
	if err != nil || len(saved) == 0 {
		return saved, err
	}
	s.app.onCaptureItemsSaved(saved)
	return saved, nil
}

func (s captureNotifyStore) SaveFile(ctx context.Context, attachmentKey string, f connector.File) error {
	if err := s.fullTextStore.SaveFile(ctx, attachmentKey, f); err != nil {
		return err
	}
	st := s.app.captureState()
	st.mu.Lock()
	s.app.scheduleCaptureRefreshLocked(st)
	return nil
}

func (a *App) onCaptureItemsSaved(saved []connector.Item) {
	var (
		primaryCount int
		firstTitle   string
		primaryKey   string
		fallbackKey  string
	)
	for _, it := range saved {
		if it.Data.ItemType == connector.ItemTypeAttachment || it.Data.ItemType == connector.ItemTypeNote {
			continue
		}
		primaryCount++
		if primaryKey == "" {
			primaryKey = it.Key
		}
		if firstTitle == "" {
			firstTitle = strings.TrimSpace(it.Data.Title)
		}
	}
	if len(saved) > 0 {
		fallbackKey = saved[0].Key
	}
	st := a.captureState()
	st.mu.Lock()
	if primaryKey != "" {
		st.refreshKeepKey = primaryKey
	} else if st.refreshKeepKey == "" && fallbackKey != "" {
		st.refreshKeepKey = fallbackKey
	}
	st.refreshCount += primaryCount
	if st.refreshFirstTitle == "" && firstTitle != "" {
		st.refreshFirstTitle = firstTitle
	}
	a.scheduleCaptureRefreshLocked(st)
}

func (a *App) scheduleCaptureRefreshLocked(st *captureExtState) {
	if st.refreshPending {
		st.mu.Unlock()
		return
	}
	st.refreshPending = true
	st.mu.Unlock()

	a.onUI(func() {
		st.mu.Lock()
		key := st.refreshKeepKey
		count := st.refreshCount
		title := st.refreshFirstTitle
		st.refreshPending = false
		st.refreshKeepKey = ""
		st.refreshCount = 0
		st.refreshFirstTitle = ""
		st.mu.Unlock()

		var keep int64
		if key != "" && a.plugins != nil {
			keep = a.itemIDByKey(key)
		}
		a.refreshLibrary(keep)
		bumpRev(a.captureRev())
		if count > 0 {
			if count == 1 && title != "" {
				a.setStatus(trf("已从浏览器扩展保存：%s", title))
			} else {
				a.setStatus(trf("已从浏览器扩展保存 %d 个条目", count))
			}
		}
	})
}

func (a *App) startCaptureServer() {
	st := a.captureState()
	st.mu.Lock()
	opts := captureServerOptions{
		ephemeral:   st.ephemeral,
		port:        connector.CaptureDefaultPort,
		capturer:    st.capturer,
		onPairStart: st.onPairStart,
	}
	st.mu.Unlock()
	a.startCaptureServerWith(opts)
}

func (a *App) startCaptureServerWith(opts captureServerOptions) {
	if a == nil || a.st == nil {
		return
	}
	st := a.captureState()
	st.mu.Lock()
	if st.srv != nil {
		st.mu.Unlock()
		return
	}
	st.ephemeral = opts.ephemeral
	st.capturer = opts.capturer
	st.onPairStart = opts.onPairStart
	st.mu.Unlock()

	selection := connector.NewStaticSelection(a.st)
	if libs, err := a.st.Libraries(context.Background()); err == nil && len(libs) > 0 {
		selection.Set(libs[0].TreeViewID())
	}

	capturer := opts.capturer
	if capturer == nil {
		svc, err := a.translateService(context.Background())
		if err == nil && svc != nil {
			capturer = webcapture.New(webcapture.TranslateLookup{Service: svc})
		} else {
			capturer = webcapture.New(nil)
		}
	}

	port := opts.port
	if port == 0 && !opts.ephemeral {
		port = connector.CaptureDefaultPort
	}

	srv, err := connector.NewCaptureServer(connector.CaptureConfig{
		Host:       "127.0.0.1",
		Port:       port,
		Ephemeral:  opts.ephemeral,
		Version:    "10.0.7",
		Store:      captureNotifyStore{fullTextStore: fullTextStore{Store: a.st, app: a}, app: a},
		Selection:  selection,
		Prefs:      a.st,
		Importer:   a,
		Capturer:   capturer,
		TokenStore: newPrefCaptureTokenStore(a),
		Hooks: connector.CaptureHooks{
			OnPairingStart: func(ch connector.PairingChallenge) {
				st.mu.Lock()
				copyCh := ch
				st.activePair = &copyCh
				st.pairErr = ""
				cb := st.onPairStart
				st.mu.Unlock()
				if cb != nil {
					cb(ch)
				}
				a.onUI(func() {
					if installWin := a.currentCaptureInstallWindow(); installWin != nil {
						installWin.Focus()
					} else {
						a.openCapturePairDialog(ch)
					}
					bumpRev(a.captureRev())
				})
			},
			OnPairingEnd: func(pairID string, _ connector.PairingStatus) {
				st.mu.Lock()
				if st.activePair != nil && st.activePair.PairID == pairID {
					st.activePair = nil
				}
				st.mu.Unlock()
				a.onUI(func() { bumpRev(a.captureRev()) })
			},
		},
	})
	if err != nil {
		msg := tr("未启动：") + err.Error()
		st.mu.Lock()
		st.listenErr = err.Error()
		st.statusMsg = msg
		st.mu.Unlock()
		log.Print(msg)
		a.setStatus(msg)
		a.onUI(func() { bumpRev(a.captureRev()) })
		return
	}

	if err := srv.Start(); err != nil {
		var msg string
		conflict := connector.IsPortInUse(err)
		if conflict {
			msg = trf("未启动：端口 %d 已被占用（可能已打开另一个 Gotero 实例）", srv.Port())
		} else {
			msg = tr("未启动：") + err.Error()
		}
		st.mu.Lock()
		st.portConflict = conflict
		st.listenErr = err.Error()
		st.statusMsg = msg
		st.mu.Unlock()
		log.Print(msg)
		a.setStatus(msg)
		a.onUI(func() { bumpRev(a.captureRev()) })
		return
	}

	st.mu.Lock()
	st.srv = srv
	st.portConflict = false
	st.listenErr = ""
	st.statusMsg = trf("已监听 http://%s", srv.Addr())
	st.mu.Unlock()
	a.onUI(func() { bumpRev(a.captureRev()) })
}

func (a *App) stopCaptureServer() {
	st := a.deleteCaptureState()
	if st == nil {
		return
	}
	st.mu.Lock()
	win := st.pairWin
	installWin := st.installWin
	srv := st.srv
	st.pairWin = nil
	st.installWin = nil
	st.srv = nil
	st.activePair = nil
	st.mu.Unlock()
	if win != nil {
		win.Close()
	}
	if installWin != nil {
		installWin.Close()
	}
	if srv != nil {
		_ = srv.Close()
	}
}

func (a *App) listCaptureClients() []connector.PairedClient {
	if srv := a.captureServer(); srv != nil {
		if list, err := srv.ListClients(context.Background()); err == nil {
			return list
		}
	}
	if a == nil || a.st == nil {
		return nil
	}
	list, err := newPrefCaptureTokenStore(a).ListTokens(context.Background())
	if err != nil {
		return nil
	}
	return list
}

func (a *App) pendingCapturePairings() []connector.PairingChallenge {
	if srv := a.captureServer(); srv != nil {
		return srv.PendingPairings()
	}
	return nil
}

func (a *App) approveCapturePairing(pairID string) {
	srv := a.captureServer()
	if srv == nil {
		return
	}
	client, err := srv.ApprovePairing(pairID)
	st := a.captureState()
	if err != nil {
		st.mu.Lock()
		st.pairErr = tr("确认配对失败：") + err.Error()
		st.mu.Unlock()
		a.captureChanged()
		return
	}
	st.mu.Lock()
	if st.activePair != nil && st.activePair.PairID == pairID {
		st.activePair = nil
	}
	st.pairErr = ""
	st.extMsg = trf("已配对：%s", client.Name)
	win := st.pairWin
	st.mu.Unlock()

	a.setStatus(trf("已允许浏览器扩展连接：%s", client.Name))
	a.captureChanged()
	if win != nil {
		win.Close()
	}
}

func (a *App) rejectCapturePairing(pairID string) {
	srv := a.captureServer()
	if srv == nil {
		return
	}
	err := srv.RejectPairing(pairID)
	st := a.captureState()
	st.mu.Lock()
	if err != nil && !errors.Is(err, connector.ErrPairingResolved) && !errors.Is(err, connector.ErrPairingNotFound) {
		st.pairErr = tr("拒绝配对失败：") + err.Error()
		st.mu.Unlock()
		a.captureChanged()
		return
	}
	if st.activePair != nil && st.activePair.PairID == pairID {
		st.activePair = nil
	}
	st.pairErr = ""
	win := st.pairWin
	st.mu.Unlock()

	a.captureChanged()
	if win != nil {
		win.Close()
	}
}

func (a *App) revokeCaptureClient(clientID string) {
	var err error
	if srv := a.captureServer(); srv != nil {
		err = srv.RevokeToken(context.Background(), clientID)
	} else {
		err = newPrefCaptureTokenStore(a).DeleteToken(context.Background(), clientID)
	}
	st := a.captureState()
	st.mu.Lock()
	if err != nil {
		st.extMsg = tr("断开连接失败：") + err.Error()
	} else {
		st.extMsg = tr("已断开该浏览器扩展连接")
	}
	st.mu.Unlock()
	a.captureChanged()
}
