package modelmgr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	EnvModelDir = "GOTERO_OCR_MODEL_DIR"
	EnvORTLib   = "GOTERO_OCR_ORT_LIB"

	configFileName = "config.json"
	lockFileName   = ".download.lock"
	stagingDirName = ".staging"
	partialSuffix  = ".partial"
	metaSuffix     = ".meta"
)

type Status string

const (
	StatusNotInstalled Status = "not_installed"
	StatusIncomplete   Status = "incomplete"
	StatusCorrupted    Status = "corrupted"
	StatusInstalled    Status = "installed"
)

type ExternalRef struct {
	PackID  string            `json:"pack_id"`
	Version string            `json:"version"`
	Files   map[string]string `json:"files"` // specPath -> absolute path on disk (read-only ref)
}

type CustomModelSpec struct {
	ID         string `json:"id"`
	DetPath    string `json:"det_path"`
	RecPath    string `json:"rec_path"`
	DictPath   string `json:"dict_path,omitempty"`
	Unverified bool   `json:"unverified"`
}

type Config struct {
	Engine        string                     `json:"engine"`                   // "auto" | "system" | "onnx"
	Model         string                     `json:"model,omitempty"`          // preferred pack ID or custom model ID
	Device        string                     `json:"device"`                   // "auto" | "cpu"
	Recents       []string                   `json:"recents,omitempty"`        // recently selected models
	Mirrors       []string                   `json:"mirrors,omitempty"`        // optional user mirror base URLs
	RuntimePath   string                     `json:"runtime_path,omitempty"`   // optional ONNX Runtime library path
	RuntimeSHA256 string                     `json:"runtime_sha256,omitempty"` // expected SHA-256 of runtime library when pinned
	ExternalRefs  map[string]ExternalRef     `json:"external_refs,omitempty"`  // packID -> external read-only ref
	CustomModels  map[string]CustomModelSpec `json:"custom_models,omitempty"`  // customID -> unverified local paths
}

type PackState struct {
	Pack        Pack              `json:"pack"`
	Status      Status            `json:"status"`
	External    bool              `json:"external,omitempty"`
	Dir         string            `json:"dir,omitempty"`
	Files       map[string]string `json:"files,omitempty"`
	Detail      string            `json:"detail,omitempty"`
	PartialSize int64             `json:"partial_size,omitempty"`
}

type ScanMatch struct {
	Pack  Pack              `json:"pack"`
	Files map[string]string `json:"files"` // specPath -> absolute path on disk
}

type Progress struct {
	PackID     string
	File       string
	FileIndex  int
	FileCount  int
	Downloaded int64
	Total      int64
}

type DownloadOptions struct {
	Mirror   string // optional mirror prefix/override
	Client   *http.Client
	Progress func(Progress)
}

type ActiveModel struct {
	PackID        string
	RuntimePath   string
	RuntimeSHA256 string
	DetPath       string
	RecPath       string
	DictPath      string
	Unverified    bool
}

type Manager struct {
	root   string
	packs  []Pack
	client *http.Client
}

// DefaultRoot resolves the OCR model storage directory under dataDir (or
// GOTERO_OCR_MODEL_DIR if set).
func DefaultRoot(dataDir string) string {
	if env := strings.TrimSpace(os.Getenv(EnvModelDir)); env != "" {
		return env
	}
	return filepath.Join(dataDir, "models", "ocr")
}

func New(root string) *Manager {
	return NewWithPacks(root, BuiltinPacks())
}

func NewWithPacks(root string, packs []Pack) *Manager {
	cp := make([]Pack, len(packs))
	copy(cp, packs)
	return &Manager{
		root:   root,
		packs:  cp,
		client: &http.Client{Timeout: 0}, // per-request context controls cancellation
	}
}

func (m *Manager) Root() string { return m.root }

func (m *Manager) Packs() []Pack {
	cp := make([]Pack, len(m.packs))
	copy(cp, m.packs)
	return cp
}

func (m *Manager) PackByID(id string) (Pack, bool) {
	for _, p := range m.packs {
		if p.ID == id {
			return p, true
		}
	}
	return Pack{}, false
}

func (m *Manager) LoadConfig() (Config, error) {
	cfg := Config{
		Engine: "auto",
		Device: "auto",
	}
	b, err := os.ReadFile(filepath.Join(m.root, configFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, err
	}
	if cfg.Engine == "" {
		cfg.Engine = "auto"
	}
	if cfg.Device == "" {
		cfg.Device = "auto"
	}
	return cfg, nil
}

func (m *Manager) SaveConfig(cfg Config) error {
	if err := os.MkdirAll(m.root, 0o755); err != nil {
		return err
	}
	if cfg.Engine == "" {
		cfg.Engine = "auto"
	}
	if cfg.Device == "" {
		cfg.Device = "auto"
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	dst := filepath.Join(m.root, configFileName)
	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func (m *Manager) SetActiveEngine(engine, modelID string) error {
	cfg, err := m.LoadConfig()
	if err != nil {
		return err
	}
	if engine != "" {
		cfg.Engine = engine
	}
	if modelID != "" {
		cfg.Model = modelID
		cfg.Recents = pushRecent(cfg.Recents, modelID, 5)
	}
	return m.SaveConfig(cfg)
}

func pushRecent(list []string, item string, limit int) []string {
	out := make([]string, 0, min(len(list)+1, limit))
	out = append(out, item)
	for _, x := range list {
		if x == item || x == "" {
			continue
		}
		out = append(out, x)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func (m *Manager) managedDir(p Pack) string {
	return filepath.Join(m.root, p.ID+"@"+p.Version)
}

func (m *Manager) stagingDir(p Pack) string {
	return filepath.Join(m.root, stagingDirName, p.ID+"@"+p.Version)
}

// Inspect checks the 4-state installation status of packID (installed,
// incomplete, corrupted, not_installed), checking external refs first, then
// managed packs, then staging partial files.
func (m *Manager) Inspect(packID string) (PackState, error) {
	p, ok := m.PackByID(packID)
	if !ok {
		return PackState{}, fmt.Errorf("modelmgr: unknown pack %q", packID)
	}
	cfg, _ := m.LoadConfig()

	// 1. Check registered external read-only reference first.
	if ref, ok := cfg.ExternalRefs[p.ID]; ok && len(ref.Files) > 0 {
		st, valid := m.verifyPackFiles(p, ref.Files, false)
		st.External = true
		if valid {
			return st, nil
		}
		return st, nil
	}

	// 2. Check managed directory.
	dir := m.managedDir(p)
	if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
		files := make(map[string]string, len(p.Files))
		for _, f := range p.Files {
			files[f.Path] = filepath.Join(dir, filepath.FromSlash(f.Path))
		}
		st, _ := m.verifyPackFiles(p, files, p.Kind == KindModel)
		st.Dir = dir
		return st, nil
	}

	// 3. Check staging directory for resumable .partial downloads.
	sdir := m.stagingDir(p)
	if fi, err := os.Stat(sdir); err == nil && fi.IsDir() {
		var partialBytes int64
		hasAny := false
		for _, f := range p.Files {
			pp := filepath.Join(sdir, filepath.FromSlash(f.Path)+partialSuffix)
			if pfi, err := os.Stat(pp); err == nil {
				hasAny = true
				partialBytes += pfi.Size()
			}
			fp := filepath.Join(sdir, filepath.FromSlash(f.Path))
			if ffi, err := os.Stat(fp); err == nil {
				hasAny = true
				partialBytes += ffi.Size()
			}
		}
		if hasAny {
			return PackState{
				Pack:        p,
				Status:      StatusIncomplete,
				Dir:         sdir,
				PartialSize: partialBytes,
			}, nil
		}
	}

	return PackState{Pack: p, Status: StatusNotInstalled}, nil
}

func (m *Manager) verifyPackFiles(p Pack, files map[string]string, writeCache bool) (PackState, bool) {
	st := PackState{
		Pack:  p,
		Files: make(map[string]string, len(p.Files)),
	}
	for _, f := range p.Files {
		fp := files[f.Path]
		if fp == "" {
			st.Status = StatusCorrupted
			st.Detail = fmt.Sprintf("missing file %s", f.Path)
			return st, false
		}
		var ok bool
		var err error
		if p.Kind == KindRuntime {
			ok, err = VerifyExecutable(fp, f.SHA256)
		} else {
			ok, err = VerifyModelFile(fp, f.SHA256, f.Bytes, writeCache)
		}
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				st.Status = StatusCorrupted
				st.Detail = fmt.Sprintf("missing file %s", f.Path)
				return st, false
			}
			st.Status = StatusCorrupted
			st.Detail = err.Error()
			return st, false
		}
		if !ok {
			st.Status = StatusCorrupted
			st.Detail = fmt.Sprintf("checksum mismatch for %s", f.Path)
			return st, false
		}
		st.Files[f.Path] = fp
	}
	st.Status = StatusInstalled
	return st, true
}

func (m *Manager) InspectAll() []PackState {
	out := make([]PackState, 0, len(m.packs))
	for _, p := range m.packs {
		st, err := m.Inspect(p.ID)
		if err == nil {
			out = append(out, st)
		}
	}
	return out
}

// ScanDirectory scans dir (up to depth 3) for existing files matching any
// built-in pack solely by SHA-256 hash (never by filename). It does not copy,
// move, or modify any files.
func (m *Manager) ScanDirectory(ctx context.Context, dir string) ([]ScanMatch, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(absDir)
	if err != nil {
		return nil, err
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("modelmgr: %s is not a directory", absDir)
	}

	// Build a set of target hashes (and optional size filter when every pack
	// referencing that hash declares a non-zero byte size).
	wantHashes := map[string]bool{}
	wantSizes := map[int64]bool{}
	anyUnknownSize := false
	for _, p := range m.packs {
		for _, f := range p.Files {
			if f.SHA256 == "" {
				continue
			}
			wantHashes[strings.ToLower(f.SHA256)] = true
			if f.Bytes > 0 {
				wantSizes[f.Bytes] = true
			} else {
				anyUnknownSize = true
			}
		}
	}

	foundByHash := map[string]string{}
	baseDepth := strings.Count(filepath.Clean(absDir), string(os.PathSeparator))
	err = filepath.WalkDir(absDir, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			depth := strings.Count(filepath.Clean(path), string(os.PathSeparator)) - baseDepth
			if depth > 3 {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		// Skip sidecars and partial downloads.
		name := d.Name()
		if strings.HasSuffix(name, partialSuffix) || strings.HasSuffix(name, verifiedSuffix) || strings.HasSuffix(name, metaSuffix) {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() == 0 {
			return nil
		}
		if !anyUnknownSize && !wantSizes[info.Size()] {
			return nil
		}
		// Avoid hashing gigantic unrelated files (> 512 MiB).
		if info.Size() > 512<<20 {
			return nil
		}
		h, _, err := HashFile(path)
		if err != nil {
			return nil
		}
		h = strings.ToLower(h)
		if wantHashes[h] {
			if _, exists := foundByHash[h]; !exists {
				foundByHash[h] = path
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	var matches []ScanMatch
	for _, p := range m.packs {
		if len(p.Files) == 0 {
			continue
		}
		files := make(map[string]string, len(p.Files))
		allFound := true
		for _, f := range p.Files {
			fp, ok := foundByHash[strings.ToLower(f.SHA256)]
			if !ok {
				allFound = false
				break
			}
			files[f.Path] = fp
		}
		if allFound {
			matches = append(matches, ScanMatch{Pack: p, Files: files})
		}
	}
	return matches, nil
}

// RegisterExternal registers a hash-verified external pack as a read-only
// reference in config.json without copying, moving, or modifying user files.
func (m *Manager) RegisterExternal(match ScanMatch) error {
	p, ok := m.PackByID(match.Pack.ID)
	if !ok {
		return fmt.Errorf("modelmgr: unknown pack %q", match.Pack.ID)
	}
	st, valid := m.verifyPackFiles(p, match.Files, false)
	if !valid {
		return fmt.Errorf("modelmgr: external files for %s failed verification: %s", p.ID, st.Detail)
	}
	cfg, err := m.LoadConfig()
	if err != nil {
		return err
	}
	if cfg.ExternalRefs == nil {
		cfg.ExternalRefs = map[string]ExternalRef{}
	}
	cfg.ExternalRefs[p.ID] = ExternalRef{
		PackID:  p.ID,
		Version: p.Version,
		Files:   st.Files,
	}
	return m.SaveConfig(cfg)
}

// RegisterCustomModel registers a user-supplied custom det/rec/dict path set,
// explicitly marked Unverified per ADR-0006.
func (m *Manager) RegisterCustomModel(spec CustomModelSpec) error {
	if strings.TrimSpace(spec.ID) == "" {
		return errors.New("modelmgr: custom model ID is required")
	}
	if _, err := os.Stat(spec.DetPath); err != nil {
		return fmt.Errorf("modelmgr: det model not found: %w", err)
	}
	if _, err := os.Stat(spec.RecPath); err != nil {
		return fmt.Errorf("modelmgr: rec model not found: %w", err)
	}
	if spec.DictPath != "" {
		if _, err := os.Stat(spec.DictPath); err != nil {
			return fmt.Errorf("modelmgr: dict file not found: %w", err)
		}
	}
	spec.Unverified = true
	cfg, err := m.LoadConfig()
	if err != nil {
		return err
	}
	if cfg.CustomModels == nil {
		cfg.CustomModels = map[string]CustomModelSpec{}
	}
	cfg.CustomModels[spec.ID] = spec
	return m.SaveConfig(cfg)
}

// Download fetches all files of packID into .staging with OS flock, Range +
// If-Range resumption, multi-mirror failover, SHA-256 verification, and atomic
// directory rename on completion.
func (m *Manager) Download(ctx context.Context, packID string, opt DownloadOptions) (PackState, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	p, ok := m.PackByID(packID)
	if !ok {
		return PackState{}, fmt.Errorf("modelmgr: unknown pack %q", packID)
	}
	if err := os.MkdirAll(m.root, 0o755); err != nil {
		return PackState{}, err
	}
	lock, err := acquireFileLock(filepath.Join(m.root, lockFileName))
	if err != nil {
		return PackState{}, fmt.Errorf("modelmgr: lock: %w", err)
	}
	defer lock.Release()

	// If already installed and verified, skip downloading.
	if st, err := m.Inspect(packID); err == nil && st.Status == StatusInstalled {
		return st, nil
	}

	sdir := m.stagingDir(p)
	if err := os.MkdirAll(sdir, 0o755); err != nil {
		return PackState{}, err
	}

	client := opt.Client
	if client == nil {
		client = m.client
	}

	cfg, _ := m.LoadConfig()
	for i, f := range p.Files {
		if err := validateRelPath(f.Path); err != nil {
			return PackState{}, err
		}
		finalInStage := filepath.Join(sdir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(finalInStage), 0o755); err != nil {
			return PackState{}, err
		}

		// Already staged and verified from an earlier interrupted pack download?
		if ok, err := verifyStagedFile(p.Kind, finalInStage, f); err == nil && ok {
			continue
		}

		urls := buildCandidateURLs(f, opt.Mirror, cfg.Mirrors)
		if len(urls) == 0 {
			return PackState{}, fmt.Errorf("modelmgr: no download URLs for %s/%s", p.ID, f.Path)
		}

		partialPath := finalInStage + partialSuffix
		if err := downloadFileResumable(ctx, client, urls, partialPath, f, func(downloaded, total int64) {
			if opt.Progress != nil {
				opt.Progress(Progress{
					PackID:     p.ID,
					File:       f.Path,
					FileIndex:  i,
					FileCount:  len(p.Files),
					Downloaded: downloaded,
					Total:      total,
				})
			}
		}); err != nil {
			return PackState{}, fmt.Errorf("modelmgr: download %s/%s: %w", p.ID, f.Path, err)
		}

		// Strict SHA-256 verification before promoting out of .partial.
		gotHash, gotBytes, err := HashFile(partialPath)
		if err != nil {
			return PackState{}, err
		}
		if f.Bytes > 0 && gotBytes != f.Bytes {
			_ = os.Remove(partialPath)
			_ = os.Remove(partialPath + metaSuffix)
			return PackState{}, fmt.Errorf("modelmgr: %s/%s size mismatch: got %d, want %d", p.ID, f.Path, gotBytes, f.Bytes)
		}
		if f.SHA256 != "" && !strings.EqualFold(gotHash, f.SHA256) {
			_ = os.Remove(partialPath)
			_ = os.Remove(partialPath + metaSuffix)
			return PackState{}, fmt.Errorf("modelmgr: %s/%s sha256 mismatch: got %s, want %s", p.ID, f.Path, gotHash, f.SHA256)
		}

		if err := os.Rename(partialPath, finalInStage); err != nil {
			return PackState{}, err
		}
		_ = os.Remove(partialPath + metaSuffix)

		// Write Hex-style fast-stat .verified.json for model weights only
		// (executables are always full-hashed on load).
		if p.Kind == KindModel && f.SHA256 != "" {
			if fi, err := os.Stat(finalInStage); err == nil {
				_ = writeVerifiedMeta(finalInStage+verifiedSuffix, VerifiedMeta{
					Bytes:      gotBytes,
					SHA256:     gotHash,
					ModifiedNS: fi.ModTime().UnixNano(),
				})
			}
		}
	}

	// Atomic whole-pack promotion: replace any previous managed dir cleanly.
	finalDir := m.managedDir(p)
	if _, err := os.Stat(finalDir); err == nil {
		backupDir := finalDir + ".old-" + fmt.Sprintf("%d", time.Now().UnixNano())
		if err := os.Rename(finalDir, backupDir); err != nil {
			return PackState{}, err
		}
		if err := os.Rename(sdir, finalDir); err != nil {
			_ = os.Rename(backupDir, finalDir)
			return PackState{}, err
		}
		_ = os.RemoveAll(backupDir)
	} else {
		if err := os.Rename(sdir, finalDir); err != nil {
			return PackState{}, err
		}
	}
	// Clean up empty .staging directory if nothing else is in progress.
	_ = os.Remove(filepath.Join(m.root, stagingDirName))

	return m.Inspect(packID)
}

// Remove deletes a managed pack directory or unregisters an external read-only
// reference (never deleting external user files on disk).
func (m *Manager) Remove(packID string) error {
	p, ok := m.PackByID(packID)
	if !ok {
		return fmt.Errorf("modelmgr: unknown pack %q", packID)
	}
	cfg, err := m.LoadConfig()
	if err == nil && cfg.ExternalRefs != nil {
		if _, isExt := cfg.ExternalRefs[p.ID]; isExt {
			delete(cfg.ExternalRefs, p.ID)
			if cfg.Model == p.ID {
				cfg.Model = ""
			}
			return m.SaveConfig(cfg)
		}
	}
	if err := os.RemoveAll(m.managedDir(p)); err != nil {
		return err
	}
	_ = os.RemoveAll(m.stagingDir(p))
	return nil
}

// ResolveActive resolves the ONNX runtime library path and verified model file
// paths for the given document languages.
func (m *Manager) ResolveActive(languages []string) (ActiveModel, error) {
	cfg, err := m.LoadConfig()
	if err != nil {
		return ActiveModel{}, err
	}

	rtPath, rtSHA, err := m.resolveRuntime(cfg)
	if err != nil {
		return ActiveModel{}, err
	}

	// Custom user-supplied model explicitly selected?
	if cfg.Model != "" {
		if cm, ok := cfg.CustomModels[cfg.Model]; ok {
			return ActiveModel{
				PackID:        cm.ID,
				RuntimePath:   rtPath,
				RuntimeSHA256: rtSHA,
				DetPath:       cm.DetPath,
				RecPath:       cm.RecPath,
				DictPath:      cm.DictPath,
				Unverified:    true,
			}, nil
		}
	}

	// Determine candidate pack order: routed pack for requested languages first,
	// then explicit configured model, then any installed model pack fallback.
	var candidates []string
	routed := RouteModelPack(languages)
	if len(languages) > 0 {
		candidates = append(candidates, routed)
	}
	if cfg.Model != "" && cfg.Model != routed {
		candidates = append(candidates, cfg.Model)
	}
	if len(languages) == 0 {
		candidates = append(candidates, routed)
	}
	for _, p := range m.packs {
		if p.Kind == KindModel {
			candidates = append(candidates, p.ID)
		}
	}

	seen := map[string]bool{}
	for _, id := range candidates {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		st, err := m.Inspect(id)
		if err != nil || st.Status != StatusInstalled {
			continue
		}
		det := st.Files["det.onnx"]
		rec := st.Files["rec.onnx"]
		if det == "" || rec == "" {
			continue
		}
		return ActiveModel{
			PackID:        id,
			RuntimePath:   rtPath,
			RuntimeSHA256: rtSHA,
			DetPath:       det,
			RecPath:       rec,
			DictPath:      st.Files["dict.txt"],
		}, nil
	}

	return ActiveModel{}, fmt.Errorf("modelmgr: no installed OCR model pack (recommended: %s)", routed)
}

func (m *Manager) resolveRuntime(cfg Config) (string, string, error) {
	// 1. Explicit environment override (primarily for dev/testing/packaging).
	if env := strings.TrimSpace(os.Getenv(EnvORTLib)); env != "" {
		if _, err := os.Stat(env); err != nil {
			return "", "", fmt.Errorf("modelmgr: %s=%s: %w", EnvORTLib, env, err)
		}
		return env, "", nil
	}
	// 2. Configured runtime path in config.json (always full SHA-256 verified when pinned).
	if cfg.RuntimePath != "" {
		if cfg.RuntimeSHA256 != "" {
			ok, err := VerifyExecutable(cfg.RuntimePath, cfg.RuntimeSHA256)
			if err != nil {
				return "", "", fmt.Errorf("modelmgr: runtime %s: %w", cfg.RuntimePath, err)
			}
			if !ok {
				return "", "", fmt.Errorf("modelmgr: runtime %s failed sha256 verification", cfg.RuntimePath)
			}
		} else if _, err := os.Stat(cfg.RuntimePath); err != nil {
			return "", "", fmt.Errorf("modelmgr: runtime %s: %w", cfg.RuntimePath, err)
		}
		return cfg.RuntimePath, cfg.RuntimeSHA256, nil
	}
	// 3. Managed runtime under <root>/runtime/<libname>.
	libName := CurrentRuntimeLibraryName()
	managed := filepath.Join(m.root, "runtime", libName)
	if _, err := os.Stat(managed); err == nil {
		return managed, "", nil
	}
	return "", "", fmt.Errorf("modelmgr: ONNX Runtime library (%s) not configured", libName)
}

func validateRelPath(p string) error {
	clean := filepath.Clean(filepath.FromSlash(p))
	if filepath.IsAbs(clean) || clean == "." || strings.HasPrefix(clean, "..") {
		return fmt.Errorf("modelmgr: invalid manifest path %q", p)
	}
	return nil
}

func verifyStagedFile(kind PackKind, path string, f FileSpec) (bool, error) {
	if kind == KindRuntime {
		return VerifyExecutable(path, f.SHA256)
	}
	return VerifyModelFile(path, f.SHA256, f.Bytes, false)
}

func buildCandidateURLs(f FileSpec, explicitMirror string, cfgMirrors []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	if explicitMirror != "" {
		add(strings.TrimRight(explicitMirror, "/") + "/" + strings.TrimLeft(f.Path, "/"))
	}
	for _, mir := range cfgMirrors {
		if mir != "" {
			add(strings.TrimRight(mir, "/") + "/" + strings.TrimLeft(f.Path, "/"))
		}
	}
	for _, u := range f.URLs {
		add(u)
	}
	return out
}

type partialMeta struct {
	Validator string `json:"validator"`
}

func readPartialValidator(metaPath string) string {
	b, err := os.ReadFile(metaPath)
	if err != nil {
		return ""
	}
	var pm partialMeta
	if err := json.Unmarshal(b, &pm); err != nil {
		return ""
	}
	return pm.Validator
}

func writePartialValidator(metaPath, validator string) {
	if validator == "" {
		return
	}
	b, err := json.Marshal(partialMeta{Validator: validator})
	if err != nil {
		return
	}
	_ = os.WriteFile(metaPath, b, 0o644)
}

func downloadFileResumable(
	ctx context.Context,
	client *http.Client,
	urls []string,
	partialPath string,
	spec FileSpec,
	onProgress func(downloaded, total int64),
) error {
	var lastErr error
	for _, rawURL := range urls {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := downloadFromSingleURL(ctx, client, rawURL, partialPath, spec, onProgress)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("no mirror succeeded")
	}
	return lastErr
}

func downloadFromSingleURL(
	ctx context.Context,
	client *http.Client,
	rawURL string,
	partialPath string,
	spec FileSpec,
	onProgress func(downloaded, total int64),
) error {
	metaPath := partialPath + metaSuffix
	var offset int64
	if fi, err := os.Stat(partialPath); err == nil && fi.Mode().IsRegular() {
		offset = fi.Size()
		if spec.Bytes > 0 && offset > spec.Bytes {
			// Oversized stale partial; start fresh.
			_ = os.Remove(partialPath)
			_ = os.Remove(metaPath)
			offset = 0
		}
	}
	if spec.Bytes > 0 && offset == spec.Bytes {
		return nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	validator := readPartialValidator(metaPath)
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		if validator != "" {
			req.Header.Set("If-Range", validator)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && offset > 0 {
		// Mirror changed size or already done; reset and retry once from 0.
		_ = os.Remove(partialPath)
		_ = os.Remove(metaPath)
		return downloadFromSingleURL(ctx, client, rawURL, partialPath, spec, onProgress)
	}

	var f *os.File
	var written int64
	var total int64

	switch resp.StatusCode {
	case http.StatusPartialContent:
		f, err = os.OpenFile(partialPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			return err
		}
		written = offset
		if resp.ContentLength > 0 {
			total = offset + resp.ContentLength
		} else {
			total = spec.Bytes
		}
	case http.StatusOK:
		// Server ignored Range or If-Range failed (file changed on mirror):
		// safely truncate and restart from byte 0.
		f, err = os.OpenFile(partialPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		written = 0
		if resp.ContentLength > 0 {
			total = resp.ContentLength
		} else {
			total = spec.Bytes
		}
	default:
		return fmt.Errorf("HTTP %d from %s", resp.StatusCode, rawURL)
	}
	defer f.Close()

	if etag := resp.Header.Get("ETag"); etag != "" {
		writePartialValidator(metaPath, etag)
	} else if lm := resp.Header.Get("Last-Modified"); lm != "" {
		writePartialValidator(metaPath, lm)
	}

	buf := make([]byte, 64<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			written += int64(n)
			if onProgress != nil {
				onProgress(written, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	return f.Sync()
}
