package connector

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	ConnectorAPIVersion = 3
	DefaultPort         = 23119
	CaptureDefaultPort  = 23129
	PrefZoteroCompat    = "connector.zoteroCompat"
)

type Config struct {
	Host      string
	Port      int
	Ephemeral bool
	Version   string
	ServerID  string

	Store       Store
	Selection   Selection
	Prefs       Prefs
	Recognizer  Recognizer
	Resolvers   Resolvers
	Translators TranslatorRegistry
	Importer    Importer
	Styles      StyleInstaller
	Proxies     ProxyProvider
	Detector    Detector
	Hooks       Hooks
	MCP         http.Handler
	Word        func(agent, command, document, templateVersion string)
}

type Server struct {
	cfg       Config
	store     Store
	sel       Selection
	prefs     Prefs
	rec       Recognizer
	resolvers Resolvers
	trans     TranslatorRegistry
	importer  Importer
	styles    StyleInstaller
	proxies   ProxyProvider
	detector  Detector

	sessions *SessionManager

	httpServer *http.Server
	listener   net.Listener
	port       int
	serverID   string
}

type PortInUseError struct {
	Addr          string
	Port          int
	Zotero        bool
	ZoteroVersion string
}

func (e *PortInUseError) Error() string {
	if e.Zotero {
		if e.ZoteroVersion != "" {
			return fmt.Sprintf("connector: port %d is already in use by a running Zotero %s (GET http://127.0.0.1:%d/connector/ping answered)", e.Port, e.ZoteroVersion, e.Port)
		}
		return fmt.Sprintf("connector: port %d is already in use by another Zotero instance", e.Port)
	}
	return fmt.Sprintf("connector: port %d is already in use by another process", e.Port)
}

func IsPortInUse(err error) bool {
	var p *PortInUseError
	return errors.As(err, &p)
}

func New(cfg Config) (*Server, error) {
	if cfg.Store == nil {
		return nil, errors.New("connector: Store is required")
	}
	if cfg.Host == "" {
		cfg.Host = "127.0.0.1"
	}
	if cfg.Port == 0 {
		cfg.Port = DefaultPort
	}
	if cfg.Version == "" {
		cfg.Version = "10.0.7"
	}
	if cfg.ServerID == "" {
		cfg.ServerID = newServerID()
	}
	s := &Server{
		cfg:       cfg,
		store:     cfg.Store,
		sel:       cfg.Selection,
		prefs:     cfg.Prefs,
		rec:       cfg.Recognizer,
		resolvers: cfg.Resolvers,
		trans:     cfg.Translators,
		importer:  cfg.Importer,
		styles:    cfg.Styles,
		proxies:   cfg.Proxies,
		detector:  cfg.Detector,
		sessions:  NewSessionManager(),
		serverID:  cfg.ServerID,
	}
	if s.sel == nil {
		s.sel = &StaticSelection{store: cfg.Store}
	}
	if s.prefs == nil {
		s.prefs = NoPrefs{}
	}
	if s.rec == nil {
		s.rec = NoRecognizer{}
	}
	if s.resolvers == nil {
		s.resolvers = NoResolvers{}
	}
	if s.trans == nil {
		s.trans = NoTranslators{}
	}
	if s.styles == nil {
		s.styles = TitleStyleInstaller{}
	}
	if s.proxies == nil {
		s.proxies = NoProxies{}
	}
	return s, nil
}

func (s *Server) Start() error {
	listenPort := s.cfg.Port
	if s.cfg.Ephemeral {
		listenPort = 0
	}
	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(listenPort))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if isAddrInUse(err) {
			probe := ProbeZotero(context.Background(), s.cfg.Port)
			return &PortInUseError{
				Addr:          addr,
				Port:          s.cfg.Port,
				Zotero:        probe.Zotero,
				ZoteroVersion: probe.Version,
			}
		}
		return fmt.Errorf("connector: listen on %s: %w", addr, err)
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

func (s *Server) Close() error {
	if s.httpServer == nil {
		return nil
	}
	s.sessions.mu.Lock()
	for id := range s.sessions.sessions {
		delete(s.sessions.sessions, id)
	}
	s.sessions.mu.Unlock()
	return s.httpServer.Close()
}

func (s *Server) Port() int {
	if s.port != 0 {
		return s.port
	}
	return s.cfg.Port
}

func (s *Server) Addr() string {
	return net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.Port()))
}

func (s *Server) Sessions() *SessionManager { return s.sessions }

func (s *Server) selection() Selection {
	if s.sel == nil {
		return nil
	}
	return s.sel
}

func (s *Server) translators() TranslatorRegistry {
	if s.trans == nil {
		return NoTranslators{}
	}
	return s.trans
}

func (s *Server) recognizer() Recognizer {
	if s.rec == nil {
		return NoRecognizer{}
	}
	return s.rec
}

func isAddrInUse(err error) bool {
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	var errno syscall.Errno
	if errors.As(err, &errno) && (errno == 10048 || errno == 10013) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "address already in use") ||
		strings.Contains(msg, "Only one usage of each socket address") ||
		strings.Contains(msg, "permission denied") && strings.Contains(msg, "connect")
}

type ProbeResult struct {
	Zotero  bool
	Version string
}

func ProbeZotero(ctx context.Context, port int) ProbeResult {
	ctx, cancel := context.WithTimeout(ctx, 700*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(port)+"/connector/ping", nil)
	if err != nil {
		return ProbeResult{}
	}
	req.Header.Set("X-Zotero-Connector-API-Version", strconv.Itoa(ConnectorAPIVersion))
	req.Header.Set("User-Agent", "gotero-connector/1.0")
	client := &http.Client{Timeout: 700 * time.Millisecond}
	resp, err := client.Do(req)
	if err != nil {
		return ProbeResult{}
	}
	defer resp.Body.Close()
	version := resp.Header.Get("X-Zotero-Version")
	if version == "" {
		return ProbeResult{}
	}
	return ProbeResult{Zotero: true, Version: version}
}

func newServerID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	const chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	out := make([]byte, 12)
	for i, v := range b {
		out[i] = chars[int(v)%len(chars)]
	}
	return string(out)
}

func (s *Server) saveTarget(ctx context.Context, allowReadOnly, allowFilesReadOnly bool) (Target, error) {
	t, err := s.sel.SelectedTarget(ctx)
	if err != nil || t.Library.ID == 0 {
		return s.userLibrary(ctx)
	}
	usable := allowReadOnly || (t.Editable && allowFilesReadOnly) || t.Library.FilesEditable
	if usable {
		return t, nil
	}
	fallback, err := s.userLibrary(ctx)
	if err != nil {
		return Target{}, err
	}
	_ = s.sel.SelectTarget(ctx, fallback.TreeViewID())
	return fallback, nil
}

func (s *Server) userLibrary(ctx context.Context) (Target, error) {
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

func NewStaticSelection(store Store) *StaticSelection {
	return &StaticSelection{store: store}
}

type StaticSelection struct {
	store Store
	mu    sync.Mutex
	id    string
}

func (s *StaticSelection) SelectedTarget(ctx context.Context) (Target, error) {
	s.mu.Lock()
	id := s.id
	s.mu.Unlock()
	if id == "" {
		return Target{}, ErrNotFound
	}
	return s.store.ResolveTarget(ctx, id)
}

func (s *StaticSelection) SelectTarget(_ context.Context, treeViewID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.id = treeViewID
	return nil
}

func (s *StaticSelection) Set(treeViewID string) {
	_ = s.SelectTarget(context.Background(), treeViewID)
}

type NoPrefs struct{}

func (NoPrefs) PrefBool(_ string, fallback bool) bool { return fallback }

func (s *Server) automaticSnapshots() bool {
	return s.prefs.PrefBool(PrefAutomaticSnapshots, true)
}

func (s *Server) downloadAssociatedFiles() bool {
	return s.prefs.PrefBool(PrefDownloadAssociatedFiles, true)
}

func (s *Server) automaticTags() bool {
	return s.prefs.PrefBool(PrefAutomaticTags, true)
}

func (s *Server) zoteroCompatEnabled() bool {
	return s.prefs.PrefBool(PrefZoteroCompat, true)
}

func (s *Server) applyTagTypes(datas []ItemData) {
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

type NoRecognizer struct{}

func (NoRecognizer) CanRecognize(context.Context, Item) bool { return false }
func (NoRecognizer) Recognize(context.Context, Item) (Item, error) {
	return Item{}, ErrNotFound
}

type NoResolvers struct{}

func (NoResolvers) Resolvers(context.Context, Item) ([]FileResolver, error) { return nil, nil }
func (NoResolvers) SaveFromResolver(context.Context, Item, []FileResolver) (Item, error) {
	return Item{}, ErrNotFound
}

type NoTranslators struct{}

func (NoTranslators) All(context.Context) ([]Translator, error)                    { return nil, nil }
func (NoTranslators) WebTranslators(context.Context, string) ([]Translator, error) { return nil, nil }
func (NoTranslators) Get(context.Context, string) (Translator, error) {
	return Translator{}, ErrNotFound
}
func (NoTranslators) Code(context.Context, string) (string, error)   { return "", ErrNotFound }
func (NoTranslators) Hashes(context.Context) (string, string, error) { return "", "", nil }

type NoProxies struct{}

func (NoProxies) Proxies(context.Context) ([]map[string]any, error) { return []map[string]any{}, nil }
func (NoProxies) Hostnames(context.Context) ([]string, error)       { return []string{}, nil }
