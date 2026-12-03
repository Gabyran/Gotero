package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const CaptureAPIVersion = 1

// WebCapturer extracts structured ItemData from an HTML web page.
type WebCapturer interface {
	Capture(ctx context.Context, pageURL, html string) (ItemData, error)
}

type CaptureHooks struct {
	OnPairingStart func(req PairingChallenge)
	OnPairingEnd   func(pairID string, status PairingStatus)
}

type CaptureConfig struct {
	Host       string
	Port       int
	Ephemeral  bool
	Version    string
	PairingTTL time.Duration

	Store      Store
	Selection  Selection
	Prefs      Prefs
	Importer   Importer
	Capturer   WebCapturer
	TokenStore CaptureTokenStore
	Hooks      CaptureHooks
}

type CaptureServer struct {
	cfg        CaptureConfig
	store      Store
	sel        Selection
	prefs      Prefs
	importer   Importer
	capturer   WebCapturer
	pairing    *PairingManager
	httpServer *http.Server
	listener   net.Listener
	port       int
}

func NewCaptureServer(cfg CaptureConfig) (*CaptureServer, error) {
	if cfg.Store == nil {
		return nil, errors.New("connector: Store is required")
	}
	if cfg.Host == "" {
		cfg.Host = "127.0.0.1"
	}
	if cfg.Port == 0 {
		cfg.Port = CaptureDefaultPort
	}
	if cfg.Version == "" {
		cfg.Version = "10.0.7"
	}
	sel := cfg.Selection
	if sel == nil {
		sel = &StaticSelection{store: cfg.Store}
	}
	prefs := cfg.Prefs
	if prefs == nil {
		prefs = NoPrefs{}
	}
	importer := cfg.Importer
	if importer == nil {
		importer = newNativeCaptureImporter()
	}
	return &CaptureServer{
		cfg:      cfg,
		store:    cfg.Store,
		sel:      sel,
		prefs:    prefs,
		importer: importer,
		capturer: cfg.Capturer,
		pairing:  NewPairingManager(cfg.TokenStore, cfg.PairingTTL),
	}, nil
}

func (s *CaptureServer) Start() error {
	listenPort := s.cfg.Port
	if s.cfg.Ephemeral {
		listenPort = 0
	}
	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(listenPort))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if isAddrInUse(err) {
			return &PortInUseError{
				Addr: addr,
				Port: s.cfg.Port,
			}
		}
		return fmt.Errorf("connector: capture listen on %s: %w", addr, err)
	}
	s.listener = ln
	s.port = ln.Addr().(*net.TCPAddr).Port
	s.httpServer = &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = s.httpServer.Serve(ln)
	}()
	return nil
}

func (s *CaptureServer) Close() error {
	if s.httpServer == nil {
		return nil
	}
	return s.httpServer.Close()
}

func (s *CaptureServer) Port() int {
	if s.port != 0 {
		return s.port
	}
	return s.cfg.Port
}

func (s *CaptureServer) Addr() string {
	return net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.Port()))
}

func (s *CaptureServer) PendingPairings() []PairingChallenge {
	return s.pairing.PendingPairings()
}

func (s *CaptureServer) ApprovePairing(pairID string) (PairedClient, error) {
	client, err := s.pairing.ApprovePairing(context.Background(), pairID)
	if err == nil && s.cfg.Hooks.OnPairingEnd != nil {
		s.cfg.Hooks.OnPairingEnd(pairID, PairingApproved)
	}
	return client, err
}

func (s *CaptureServer) RejectPairing(pairID string) error {
	err := s.pairing.RejectPairing(pairID)
	if err == nil && s.cfg.Hooks.OnPairingEnd != nil {
		s.cfg.Hooks.OnPairingEnd(pairID, PairingRejected)
	}
	return err
}

func (s *CaptureServer) ListClients(ctx context.Context) ([]PairedClient, error) {
	return s.pairing.ListClients(ctx)
}

func (s *CaptureServer) RevokeToken(ctx context.Context, clientID string) error {
	return s.pairing.RevokeToken(ctx, clientID)
}

func (s *CaptureServer) SetClock(now func() time.Time) {
	s.pairing.mu.Lock()
	s.pairing.now = now
	s.pairing.mu.Unlock()
}

func (s *CaptureServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Gotero-Version", s.cfg.Version)
	h.Set("X-Gotero-Capture-API-Version", strconv.Itoa(CaptureAPIVersion))

	// Allow browser extensions (Chrome/Edge MV3, Firefox with changing extension IDs)
	// without maintaining a fixed Origin allowlist, while never whitelisting zotero.org.
	origin := r.Header.Get("Origin")
	if !strings.EqualFold(origin, "https://www.zotero.org") && !strings.EqualFold(origin, "http://www.zotero.org") {
		h.Set("Access-Control-Allow-Origin", "*")
		h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
	}

	if !hostRe.MatchString(r.Host) {
		writeCaptureJSON(w, http.StatusBadRequest, map[string]string{"error": "INVALID_HOST"})
		return
	}

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	switch r.URL.Path {
	case "/gotero/v1/pair/start":
		if r.Method != http.MethodPost {
			writeCaptureJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "METHOD_NOT_ALLOWED"})
			return
		}
		s.handlePairStart(w, r)
		return
	case "/gotero/v1/pair/status":
		if r.Method != http.MethodGet {
			writeCaptureJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "METHOD_NOT_ALLOWED"})
			return
		}
		s.handlePairStatus(w, r)
		return
	}

	// All remaining /gotero/v1/* routes require a valid Bearer token.
	token, ok := bearerToken(r.Header.Get("Authorization"))
	if !ok {
		writeCaptureJSON(w, http.StatusUnauthorized, map[string]string{"error": "UNAUTHORIZED"})
		return
	}
	client, valid := s.pairing.Authenticate(r.Context(), token)
	if !valid {
		writeCaptureJSON(w, http.StatusUnauthorized, map[string]string{"error": "UNAUTHORIZED"})
		return
	}

	switch r.URL.Path {
	case "/gotero/v1/ping":
		if r.Method != http.MethodGet {
			writeCaptureJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "METHOD_NOT_ALLOWED"})
			return
		}
		s.handleCapturePing(w, r, client)
	case "/gotero/v1/targets":
		if r.Method != http.MethodGet {
			writeCaptureJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "METHOD_NOT_ALLOWED"})
			return
		}
		s.handleCaptureTargets(w, r)
	case "/gotero/v1/capture":
		if r.Method != http.MethodPost {
			writeCaptureJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "METHOD_NOT_ALLOWED"})
			return
		}
		s.handleCapturePage(w, r)
	case "/gotero/v1/import":
		if r.Method != http.MethodPost {
			writeCaptureJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "METHOD_NOT_ALLOWED"})
			return
		}
		s.handleCaptureImport(w, r)
	case "/gotero/v1/save":
		if r.Method != http.MethodPost {
			writeCaptureJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "METHOD_NOT_ALLOWED"})
			return
		}
		s.handleCaptureSave(w, r)
	default:
		writeCaptureJSON(w, http.StatusNotFound, map[string]string{"error": "NOT_FOUND"})
	}
}

func bearerToken(auth string) (string, bool) {
	if auth == "" {
		return "", false
	}
	parts := strings.SplitN(auth, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	tok := strings.TrimSpace(parts[1])
	if tok == "" {
		return "", false
	}
	return tok, true
}

func readCaptureBody(r *http.Request) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r.Body, maxBodyBytes))
}

func writeCaptureJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func (s *CaptureServer) automaticSnapshots() bool {
	return s.prefs.PrefBool(PrefAutomaticSnapshots, true)
}

func (s *CaptureServer) automaticTags() bool {
	return s.prefs.PrefBool(PrefAutomaticTags, true)
}

func (s *CaptureServer) applyCaptureTagTypes(datas []ItemData) {
	if s.automaticTags() {
		for i := range datas {
			for j := range datas[i].Tags {
				datas[i].Tags[j].Type = 1
			}
		}
		return
	}
	for i := range datas {
		datas[i].Tags = nil
	}
}

func (s *CaptureServer) resolveSaveTarget(ctx context.Context, targetID string) (Target, error) {
	if targetID != "" {
		t, err := s.store.ResolveTarget(ctx, targetID)
		if err != nil {
			return Target{}, err
		}
		if s.sel != nil {
			_ = s.sel.SelectTarget(ctx, t.TreeViewID())
		}
		return t, nil
	}
	if s.sel != nil {
		if t, err := s.sel.SelectedTarget(ctx); err == nil && t.Library.ID != 0 {
			if t.Editable {
				return t, nil
			}
		}
	}
	libs, err := s.store.Libraries(ctx)
	if err != nil {
		return Target{}, err
	}
	for _, l := range libs {
		if l.Type == LibraryTypeUser && l.Editable {
			return Target{Library: l, Editable: true}, nil
		}
	}
	return Target{}, ErrNotFound
}
