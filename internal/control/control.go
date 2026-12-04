package control

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"gotero/internal/ops"
)

const (
	descriptorFileName = "control.json"
	socketFileName     = "control.sock"
	maxUnixPathLen     = 100
	discoverTimeout    = 400 * time.Millisecond
	maxExecBodyBytes   = 64 << 20
)

// Descriptor describes a running Gotero control endpoint persisted in <dataDir>/control.json.
type Descriptor struct {
	PID       int    `json:"pid"`
	Token     string `json:"token"`
	Transport string `json:"transport"`
	Addr      string `json:"addr"`
	DataDir   string `json:"dataDir"`
	Version   string `json:"version"`
}

// Config configures a local hot-reload control Server.
type Config struct {
	DataDir  string
	Version  string
	Registry *ops.Registry
	Env      func() *ops.Env
}

// Server serves the local authenticated control channel for a single dataDir.
type Server struct {
	cfg      Config
	dataDir  string
	reg      *ops.Registry
	token    string
	descPath string
	sockPath string
	sockFi   os.FileInfo
	ln       net.Listener
	httpSrv  *http.Server

	mu      sync.Mutex
	closing bool
	active  int
	drained chan struct{}

	closeOnce sync.Once
	closeErr  error
}

// Start starts the control server and atomically writes <dataDir>/control.json.
func Start(cfg Config) (*Server, error) {
	if strings.TrimSpace(cfg.DataDir) == "" {
		return nil, errors.New("control: DataDir is required")
	}
	dataDir := filepath.Clean(cfg.DataDir)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("control: mkdir %s: %w", dataDir, err)
	}

	var rawTok [32]byte
	if _, err := rand.Read(rawTok[:]); err != nil {
		return nil, fmt.Errorf("control: generate token: %w", err)
	}
	token := hex.EncodeToString(rawTok[:])

	reg := cfg.Registry
	if reg == nil {
		reg = ops.NewRegistry()
	}

	ln, transport, addr, sockPath, sockFi, err := listenControl(dataDir)
	if err != nil {
		return nil, err
	}

	descPath := filepath.Join(dataDir, descriptorFileName)
	desc := Descriptor{
		PID:       os.Getpid(),
		Token:     token,
		Transport: transport,
		Addr:      addr,
		DataDir:   dataDir,
		Version:   cfg.Version,
	}
	if err := writeDescriptorAtomic(descPath, desc); err != nil {
		_ = ln.Close()
		if sockPath != "" {
			_ = os.Remove(sockPath)
		}
		return nil, fmt.Errorf("control: write descriptor: %w", err)
	}

	s := &Server{
		cfg:      cfg,
		dataDir:  dataDir,
		reg:      reg,
		token:    token,
		descPath: descPath,
		sockPath: sockPath,
		sockFi:   sockFi,
		ln:       ln,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/ping", s.handlePing)
	mux.HandleFunc("/v1/actions", s.handleActions)
	mux.HandleFunc("/v1/exec", s.handleExec)

	s.httpSrv = &http.Server{
		Handler:           s.withAuth(mux),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	return s, nil
}

func listenControl(dataDir string) (ln net.Listener, transport, addr, sockPath string, sockFi os.FileInfo, err error) {
	if runtime.GOOS != "windows" {
		candidate := filepath.Join(dataDir, socketFileName)
		if len(candidate) <= maxUnixPathLen {
			if _, statErr := os.Lstat(candidate); statErr == nil {
				conn, dialErr := net.DialTimeout("unix", candidate, 200*time.Millisecond)
				if dialErr == nil {
					_ = conn.Close()
					return nil, "", "", "", nil, fmt.Errorf("control: socket already active at %s", candidate)
				}
				_ = os.Remove(candidate)
			}
			uln, listenErr := net.Listen("unix", candidate)
			if listenErr != nil {
				return nil, "", "", "", nil, fmt.Errorf("control: listen unix %s: %w", candidate, listenErr)
			}
			if ul, ok := uln.(*net.UnixListener); ok {
				ul.SetUnlinkOnClose(false)
			}
			if chmodErr := os.Chmod(candidate, 0o600); chmodErr != nil {
				_ = uln.Close()
				_ = os.Remove(candidate)
				return nil, "", "", "", nil, fmt.Errorf("control: chmod socket: %w", chmodErr)
			}
			fi, _ := os.Lstat(candidate)
			return uln, "unix", candidate, candidate, fi, nil
		}
	}

	tln, listenErr := net.Listen("tcp", "127.0.0.1:0")
	if listenErr != nil {
		return nil, "", "", "", nil, fmt.Errorf("control: listen tcp: %w", listenErr)
	}
	return tln, "tcp", tln.Addr().String(), "", nil, nil
}

func writeDescriptorAtomic(path string, desc Descriptor) error {
	raw, err := json.MarshalIndent(desc, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".control-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// DescriptorPath returns the path to <dataDir>/control.json.
func (s *Server) DescriptorPath() string {
	if s == nil {
		return ""
	}
	return s.descPath
}

// Close shuts down the server and removes the descriptor/socket files it created.
func (s *Server) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() {
		if s.httpSrv != nil {
			graceCtx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
			err := s.httpSrv.Shutdown(graceCtx)
			cancel()
			if err != nil && !errors.Is(err, http.ErrServerClosed) {
				s.mu.Lock()
				s.closing = true
				var waitCh <-chan struct{}
				if s.active > 0 {
					ch := make(chan struct{})
					s.drained = ch
					waitCh = ch
				}
				s.mu.Unlock()
				if waitCh != nil {
					select {
					case <-waitCh:
					case <-time.After(2 * time.Second):
					}
				}
				if closeErr := s.httpSrv.Close(); closeErr != nil && !errors.Is(closeErr, http.ErrServerClosed) {
					s.closeErr = closeErr
				}
			}
		}
		if s.sockPath != "" {
			if fi, err := os.Lstat(s.sockPath); err == nil {
				if s.sockFi == nil || os.SameFile(fi, s.sockFi) {
					_ = os.Remove(s.sockPath)
				}
			}
		}
		removeDescriptorIfTokenMatches(s.descPath, s.token)
	})
	return s.closeErr
}

func removeDescriptorIfTokenMatches(path, wantToken string) {
	if path == "" || wantToken == "" {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var cur Descriptor
	if err := json.Unmarshal(raw, &cur); err != nil {
		return
	}
	if cur.Token == wantToken {
		_ = os.Remove(path)
	}
}

func (s *Server) beginRequest() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return false
	}
	s.active++
	return true
}

func (s *Server) endRequest() {
	s.mu.Lock()
	s.active--
	if s.closing && s.active == 0 && s.drained != nil {
		close(s.drained)
		s.drained = nil
	}
	s.mu.Unlock()
}

func (s *Server) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.beginRequest() {
			writeHTTPError(w, http.StatusServiceUnavailable, "shutting_down", "control server shutting down")
			return
		}
		defer s.endRequest()

		const prefix = "Bearer "
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, prefix) {
			writeHTTPError(w, http.StatusUnauthorized, "unauthorized", "missing or invalid authorization token")
			return
		}
		got := auth[len(prefix):]
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			writeHTTPError(w, http.StatusUnauthorized, "unauthorized", "missing or invalid authorization token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeHTTPError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	writeHTTPJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"pid":     os.Getpid(),
		"dataDir": s.dataDir,
		"version": s.cfg.Version,
	})
}

func (s *Server) handleActions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeHTTPError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	specs := s.reg.Specs()
	if specs == nil {
		specs = []ops.ActionSpec{}
	}
	writeHTTPJSON(w, http.StatusOK, struct {
		OK      bool             `json:"ok"`
		Actions []ops.ActionSpec `json:"actions"`
	}{
		OK:      true,
		Actions: specs,
	})
}

type execHTTPRequest struct {
	Action    string          `json:"action"`
	Args      json.RawMessage `json:"args"`
	LibraryID int             `json:"libraryId"`
}

type execHTTPSuccessResponse struct {
	OK      bool          `json:"ok"`
	Data    any           `json:"data"`
	Changes ops.ChangeSet `json:"changes,omitempty"`
	Summary string        `json:"summary,omitempty"`
}

func (s *Server) handleExec(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeHTTPError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxExecBodyBytes)
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		writeHTTPError(w, http.StatusBadRequest, "invalid_input", err.Error())
		return
	}
	var req execHTTPRequest
	if err := json.Unmarshal(rawBody, &req); err != nil {
		writeHTTPError(w, http.StatusBadRequest, "invalid_input", err.Error())
		return
	}
	if strings.TrimSpace(req.Action) == "" {
		writeHTTPError(w, http.StatusBadRequest, "invalid_input", "missing action")
		return
	}

	var baseEnv ops.Env
	if s.cfg.Env != nil {
		if e := s.cfg.Env(); e != nil {
			baseEnv = *e
		}
	}
	if baseEnv.DataDir == "" {
		baseEnv.DataDir = s.dataDir
	} else {
		baseEnv.DataDir = filepath.Clean(baseEnv.DataDir)
	}
	if req.LibraryID != 0 {
		baseEnv.LibraryID = req.LibraryID
	}

	res, err := s.reg.Execute(r.Context(), &baseEnv, req.Action, req.Args)
	if err != nil {
		code := ops.ErrorCode(err)
		writeHTTPError(w, statusForErrorCode(code), code, err.Error())
		return
	}
	writeHTTPJSON(w, http.StatusOK, execHTTPSuccessResponse{
		OK:      true,
		Data:    res.Data,
		Changes: res.Changes,
		Summary: res.Summary,
	})
}

func statusForErrorCode(code string) int {
	switch code {
	case "not_found":
		return http.StatusNotFound
	case "invalid_input":
		return http.StatusBadRequest
	case "confirmation_required":
		return http.StatusConflict
	case "forbidden":
		return http.StatusForbidden
	default:
		return http.StatusInternalServerError
	}
}

func writeHTTPJSON(w http.ResponseWriter, status int, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		raw, _ = json.Marshal(map[string]any{
			"ok":    false,
			"code":  "internal",
			"error": err.Error(),
		})
		status = http.StatusInternalServerError
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}

func writeHTTPError(w http.ResponseWriter, status int, code, msg string) {
	writeHTTPJSON(w, status, map[string]any{
		"ok":    false,
		"code":  code,
		"error": msg,
	})
}

// ExecResponse holds the decoded response of a remote Action execution.
type ExecResponse struct {
	Data    json.RawMessage `json:"data"`
	Changes ops.ChangeSet   `json:"changes,omitempty"`
	Summary string          `json:"summary,omitempty"`
}

// PingInfo describes a live Gotero instance returned by /v1/ping.
type PingInfo struct {
	PID     int    `json:"pid"`
	DataDir string `json:"dataDir"`
	Version string `json:"version"`
}

// Client communicates with a running control Server for a specific dataDir.
type Client struct {
	token   string
	baseURL string
	httpCli *http.Client
}

func newClient(transport, addr, token string) (*Client, error) {
	var tr *http.Transport
	var baseURL string
	switch transport {
	case "unix":
		if strings.TrimSpace(addr) == "" {
			return nil, errors.New("control: empty unix socket address")
		}
		tr = &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", addr)
			},
			DisableCompression: true,
			MaxIdleConns:       4,
			IdleConnTimeout:    30 * time.Second,
		}
		baseURL = "http://gotero-control"
	case "tcp":
		if strings.TrimSpace(addr) == "" {
			return nil, errors.New("control: empty tcp address")
		}
		tr = &http.Transport{
			Proxy: nil,
			DialContext: (&net.Dialer{
				Timeout: 2 * time.Second,
			}).DialContext,
			DisableCompression: true,
			MaxIdleConns:       4,
			IdleConnTimeout:    30 * time.Second,
		}
		baseURL = "http://" + addr
	default:
		return nil, fmt.Errorf("control: unsupported transport %q", transport)
	}
	return &Client{
		token:   token,
		baseURL: baseURL,
		httpCli: &http.Client{Transport: tr},
	}, nil
}

// Discover checks <dataDir>/control.json and verifies liveness via /v1/ping.
func Discover(ctx context.Context, dataDir string) (*Client, bool) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	cleanDir := filepath.Clean(dataDir)
	descPath := filepath.Join(cleanDir, descriptorFileName)
	raw, err := os.ReadFile(descPath)
	if err != nil {
		return nil, false
	}
	var desc Descriptor
	if err := json.Unmarshal(raw, &desc); err != nil || desc.Token == "" || desc.Addr == "" {
		return nil, false
	}
	cli, err := newClient(desc.Transport, desc.Addr, desc.Token)
	if err != nil {
		return nil, false
	}
	pingCtx, cancel := context.WithTimeout(ctx, discoverTimeout)
	info, err := cli.Ping(pingCtx)
	cancel()
	if err != nil {
		cli.httpCli.CloseIdleConnections()
		if ctx.Err() == nil && (isDeadEndpointError(err) || (desc.PID > 0 && !processAlive(desc.PID))) {
			removeDescriptorIfTokenMatches(descPath, desc.Token)
			if desc.Transport == "unix" && desc.Addr == filepath.Join(cleanDir, socketFileName) {
				if conn, dialErr := net.DialTimeout("unix", desc.Addr, 100*time.Millisecond); dialErr == nil {
					_ = conn.Close()
				} else {
					_ = os.Remove(desc.Addr)
				}
			}
		}
		return nil, false
	}
	if !sameDataDir(info.DataDir, cleanDir) {
		cli.httpCli.CloseIdleConnections()
		return nil, false
	}
	return cli, true
}

func sameDataDir(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if ca == cb {
		return true
	}
	fia, erra := os.Stat(ca)
	fib, errb := os.Stat(cb)
	if erra == nil && errb == nil {
		return os.SameFile(fia, fib)
	}
	return false
}

// Ping queries /v1/ping on the control server.
func (c *Client) Ping(ctx context.Context) (PingInfo, error) {
	if c == nil || c.httpCli == nil {
		return PingInfo{}, errors.New("control: nil client")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/ping", nil)
	if err != nil {
		return PingInfo{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.httpCli.Do(req)
	if err != nil {
		return PingInfo{}, err
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(resp.Body)
	if err != nil {
		return PingInfo{}, fmt.Errorf("control: read ping response (status %d): %w", resp.StatusCode, err)
	}
	var body struct {
		OK      bool   `json:"ok"`
		PID     int    `json:"pid"`
		DataDir string `json:"dataDir"`
		Version string `json:"version"`
		Code    string `json:"code"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal(rawResp, &body); err != nil {
		return PingInfo{}, fmt.Errorf("control: decode ping response (status %d): %w", resp.StatusCode, err)
	}
	if !body.OK || resp.StatusCode != http.StatusOK {
		return PingInfo{}, decodeRemoteError(resp.StatusCode, body.Code, body.Error)
	}
	return PingInfo{
		PID:     body.PID,
		DataDir: body.DataDir,
		Version: body.Version,
	}, nil
}

// Actions lists all registered ActionSpecs from /v1/actions.
func (c *Client) Actions(ctx context.Context) ([]ops.ActionSpec, error) {
	if c == nil || c.httpCli == nil {
		return nil, errors.New("control: nil client")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/actions", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.httpCli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("control: read actions response (status %d): %w", resp.StatusCode, err)
	}
	var body struct {
		OK      bool             `json:"ok"`
		Actions []ops.ActionSpec `json:"actions"`
		Code    string           `json:"code"`
		Error   string           `json:"error"`
	}
	if err := json.Unmarshal(rawResp, &body); err != nil {
		return nil, fmt.Errorf("control: decode actions response (status %d): %w", resp.StatusCode, err)
	}
	if !body.OK || resp.StatusCode != http.StatusOK {
		return nil, decodeRemoteError(resp.StatusCode, body.Code, body.Error)
	}
	return body.Actions, nil
}

// Exec invokes /v1/exec for the given action and arguments.
func (c *Client) Exec(ctx context.Context, action string, args json.RawMessage, libraryID int) (ExecResponse, error) {
	if c == nil || c.httpCli == nil {
		return ExecResponse{}, errors.New("control: nil client")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	reqArgs := bytes.TrimSpace(args)
	if len(reqArgs) == 0 {
		reqArgs = json.RawMessage("{}")
	}
	payload, err := json.Marshal(execHTTPRequest{
		Action:    action,
		Args:      reqArgs,
		LibraryID: libraryID,
	})
	if err != nil {
		return ExecResponse{}, fmt.Errorf("%w: %v", ops.ErrInvalidInput, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/exec", bytes.NewReader(payload))
	if err != nil {
		return ExecResponse{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpCli.Do(req)
	if err != nil {
		return ExecResponse{}, err
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(resp.Body)
	if err != nil {
		return ExecResponse{}, fmt.Errorf("control: read exec response (status %d): %w", resp.StatusCode, err)
	}
	var body struct {
		OK      bool            `json:"ok"`
		Data    json.RawMessage `json:"data"`
		Changes ops.ChangeSet   `json:"changes"`
		Summary string          `json:"summary"`
		Code    string          `json:"code"`
		Error   string          `json:"error"`
	}
	if err := json.Unmarshal(rawResp, &body); err != nil {
		return ExecResponse{}, fmt.Errorf("control: decode exec response (status %d): %w", resp.StatusCode, err)
	}
	if !body.OK || resp.StatusCode != http.StatusOK {
		return ExecResponse{}, decodeRemoteError(resp.StatusCode, body.Code, body.Error)
	}
	return ExecResponse{
		Data:    body.Data,
		Changes: body.Changes,
		Summary: body.Summary,
	}, nil
}

func decodeRemoteError(status int, code, msg string) error {
	if msg == "" {
		msg = http.StatusText(status)
	}
	var sentinel error
	switch code {
	case "not_found":
		sentinel = ops.ErrNotFound
	case "invalid_input":
		sentinel = ops.ErrInvalidInput
	case "confirmation_required":
		sentinel = ops.ErrConfirmationRequired
	case "forbidden":
		sentinel = ops.ErrForbidden
	}
	if sentinel != nil {
		detail := strings.TrimPrefix(msg, sentinel.Error()+": ")
		if detail == sentinel.Error() || detail == "" {
			return fmt.Errorf("%w", sentinel)
		}
		return fmt.Errorf("%w: %s", sentinel, detail)
	}
	if status == http.StatusUnauthorized || code == "unauthorized" {
		return fmt.Errorf("control: unauthorized: %s", msg)
	}
	return errors.New(msg)
}
