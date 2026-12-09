package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"gotero/internal/store"
)

type Access string

const (
	AccessRead        Access = "read"
	AccessWrite       Access = "write"
	AccessDestructive Access = "destructive"
)

var (
	ErrNotFound             = errors.New("not found")
	ErrInvalidInput         = errors.New("invalid input")
	ErrConfirmationRequired = errors.New("confirmation required")
	ErrForbidden            = errors.New("forbidden")
)

func ErrorCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrNotFound):
		return "not_found"
	case errors.Is(err, ErrInvalidInput):
		return "invalid_input"
	case errors.Is(err, ErrConfirmationRequired):
		return "confirmation_required"
	case errors.Is(err, ErrForbidden):
		return "forbidden"
	default:
		return "internal"
	}
}

type ChangeSet struct {
	LibraryDirty     bool     `json:"libraryDirty,omitempty"`
	ItemKeys         []string `json:"itemKeys,omitempty"`
	CollectionKeys   []string `json:"collectionKeys,omitempty"`
	AttachmentKeys   []string `json:"attachmentKeys,omitempty"`
	PDFRewrittenKeys []string `json:"pdfRewrittenKeys,omitempty"`
	AnnotationsKeys  []string `json:"annotationsKeys,omitempty"`
	NotesChanged     bool     `json:"notesChanged,omitempty"`
	PrefsDirty       bool     `json:"prefsDirty,omitempty"`
	AutoBibDirty     bool     `json:"autoBibDirty,omitempty"`
}

func (c ChangeSet) IsEmpty() bool {
	return !c.LibraryDirty &&
		len(c.ItemKeys) == 0 &&
		len(c.CollectionKeys) == 0 &&
		len(c.AttachmentKeys) == 0 &&
		len(c.PDFRewrittenKeys) == 0 &&
		len(c.AnnotationsKeys) == 0 &&
		!c.NotesChanged &&
		!c.PrefsDirty &&
		!c.AutoBibDirty
}

func (c *ChangeSet) Merge(o ChangeSet) {
	c.LibraryDirty = c.LibraryDirty || o.LibraryDirty
	c.NotesChanged = c.NotesChanged || o.NotesChanged
	c.PrefsDirty = c.PrefsDirty || o.PrefsDirty
	c.AutoBibDirty = c.AutoBibDirty || o.AutoBibDirty
	c.ItemKeys = appendUnique(c.ItemKeys, o.ItemKeys...)
	c.CollectionKeys = appendUnique(c.CollectionKeys, o.CollectionKeys...)
	c.AttachmentKeys = appendUnique(c.AttachmentKeys, o.AttachmentKeys...)
	c.PDFRewrittenKeys = appendUnique(c.PDFRewrittenKeys, o.PDFRewrittenKeys...)
	c.AnnotationsKeys = appendUnique(c.AnnotationsKeys, o.AnnotationsKeys...)
}

func appendUnique(dst []string, vals ...string) []string {
	for _, v := range vals {
		if v == "" {
			continue
		}
		found := false
		for _, cur := range dst {
			if cur == v {
				found = true
				break
			}
		}
		if !found {
			dst = append(dst, v)
		}
	}
	return dst
}

type Result struct {
	Data    any       `json:"data"`
	Changes ChangeSet `json:"changes,omitempty"`
	Summary string    `json:"summary,omitempty"`
}

type Env struct {
	Store     *store.Store
	DataDir   string
	LibraryID int

	OnChange    func(ChangeSet)
	SyncNow     func(ctx context.Context) (any, error)
	ReplaceFile func(path string, data []byte) error
}

func (e *Env) writeFileAtomic(path string, data []byte) error {
	if e != nil && e.ReplaceFile != nil {
		return e.ReplaceFile(path, data)
	}
	return WriteFileAtomic(path, data)
}

type Action struct {
	Name        string
	MCPName     string
	Description string
	Access      Access
	InputSchema map[string]any
	Run         func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error)
}

type ActionSpec struct {
	Name        string         `json:"name"`
	MCPName     string         `json:"mcpName"`
	Description string         `json:"description"`
	Access      Access         `json:"access"`
	InputSchema map[string]any `json:"inputSchema"`
}

func (a Action) Spec() ActionSpec {
	schema := a.InputSchema
	if schema == nil {
		schema = ObjectSchema(map[string]any{})
	}
	return ActionSpec{
		Name:        a.Name,
		MCPName:     a.MCPName,
		Description: a.Description,
		Access:      a.Access,
		InputSchema: schema,
	}
}

type Registry struct {
	mu     sync.RWMutex
	byName map[string]Action
	byMCP  map[string]Action
}

var (
	defaultsMu        sync.Mutex
	defaultRegistrars []func(*Registry)
)

func RegisterDefaults(fn func(*Registry)) {
	defaultsMu.Lock()
	defer defaultsMu.Unlock()
	defaultRegistrars = append(defaultRegistrars, fn)
}

func NewEmptyRegistry() *Registry {
	return &Registry{
		byName: map[string]Action{},
		byMCP:  map[string]Action{},
	}
}

func NewRegistry() *Registry {
	r := NewEmptyRegistry()
	defaultsMu.Lock()
	regs := append([]func(*Registry){}, defaultRegistrars...)
	defaultsMu.Unlock()
	for _, fn := range regs {
		fn(r)
	}
	return r
}

func (r *Registry) Register(a Action) {
	if strings.TrimSpace(a.Name) == "" {
		panic("ops: empty action name")
	}
	if a.MCPName == "" {
		a.MCPName = strings.ReplaceAll(a.Name, ".", "_")
	}
	if a.Access == "" {
		a.Access = AccessRead
	}
	if a.Run == nil {
		panic("ops: nil Run handler for " + a.Name)
	}
	if a.InputSchema == nil {
		a.InputSchema = ObjectSchema(map[string]any{})
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.byName[a.Name]; dup {
		panic("ops: duplicate action name " + a.Name)
	}
	if _, dup := r.byMCP[a.MCPName]; dup {
		panic("ops: duplicate MCP tool name " + a.MCPName)
	}
	r.byName[a.Name] = a
	r.byMCP[a.MCPName] = a
}

func (r *Registry) Get(name string) (Action, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if a, ok := r.byName[name]; ok {
		return a, true
	}
	a, ok := r.byMCP[name]
	return a, ok
}

func (r *Registry) GetByMCP(mcpName string) (Action, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.byMCP[mcpName]
	return a, ok
}

func (r *Registry) List() []Action {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Action, 0, len(r.byName))
	for _, a := range r.byName {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (r *Registry) Specs() []ActionSpec {
	actions := r.List()
	out := make([]ActionSpec, 0, len(actions))
	for _, a := range actions {
		out = append(out, a.Spec())
	}
	return out
}

func (r *Registry) Execute(ctx context.Context, env *Env, name string, raw json.RawMessage) (Result, error) {
	if env == nil {
		return Result{}, fmt.Errorf("%w: nil env", ErrInvalidInput)
	}
	a, ok := r.Get(name)
	if !ok {
		return Result{}, fmt.Errorf("%w: unknown action %q", ErrNotFound, name)
	}
	runEnv := *env
	if runEnv.LibraryID == 0 && runEnv.Store != nil {
		lib, err := DefaultLibraryID(ctx, runEnv.Store)
		if err == nil {
			runEnv.LibraryID = lib
		}
	}
	var (
		res Result
		err error
	)
	if runEnv.Store != nil && a.Access != AccessRead && a.Name != "sync.run" {
		err = runEnv.Store.WithOplogActive(func() error {
			var runErr error
			res, runErr = a.Run(ctx, &runEnv, raw)
			return runErr
		})
	} else {
		res, err = a.Run(ctx, &runEnv, raw)
	}
	if err != nil {
		return Result{}, err
	}
	if !res.Changes.IsEmpty() && runEnv.OnChange != nil {
		runEnv.OnChange(res.Changes)
	}
	return res, nil
}
