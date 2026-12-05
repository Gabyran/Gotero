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

// Access classifies the mutation/safety level of an Action.
type Access string

const (
	AccessRead        Access = "read"
	AccessWrite       Access = "write"
	AccessDestructive Access = "destructive"
)

// Sentinel errors returned by Actions and Registry.Execute.
var (
	ErrNotFound             = errors.New("not found")
	ErrInvalidInput         = errors.New("invalid input")
	ErrConfirmationRequired = errors.New("confirmation required")
	ErrForbidden            = errors.New("forbidden")
)

// ErrorCode returns a stable machine-readable code for err.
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

// ChangeSet describes what parts of a live GUI/app state must hot-reload after an action completes.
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

// IsEmpty reports whether no reloadable state changed.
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

// Merge combines another ChangeSet into c.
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

// Result is returned by every Action execution.
type Result struct {
	Data    any       `json:"data"`
	Changes ChangeSet `json:"changes,omitempty"`
	Summary string    `json:"summary,omitempty"`
}

// Env carries the runtime dependencies needed to execute an Action.
type Env struct {
	Store     *store.Store
	DataDir   string
	LibraryID int // 0 resolves to the default user library

	// Optional hooks provided by live GUI host (nil in offline CLI/tests).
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

// Action is the single source of truth shared by GUI, CLI, HTTP MCP, and stdio MCP.
type Action struct {
	Name        string                                                                // canonical dotted name, e.g. "item.search"
	MCPName     string                                                                // snake_case MCP tool name, e.g. "search_items"
	Description string                                                                // concise description shared by CLI help and MCP tools/list
	Access      Access                                                                // read | write | destructive
	InputSchema map[string]any                                                        // JSON Schema object describing arguments
	Run         func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error)
}

// ActionSpec is the serializable descriptor of an Action (safe to send over IPC/JSON).
type ActionSpec struct {
	Name        string         `json:"name"`
	MCPName     string         `json:"mcpName"`
	Description string         `json:"description"`
	Access      Access         `json:"access"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Spec returns the serializable metadata of an Action.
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

// Registry holds all registered Actions.
type Registry struct {
	mu     sync.RWMutex
	byName map[string]Action
	byMCP  map[string]Action
}

var (
	defaultsMu        sync.Mutex
	defaultRegistrars []func(*Registry)
)

// RegisterDefaults registers a domain registrar invoked by NewRegistry().
// Domain packages/files call this from func init() so new action groups can be added
// without modifying registry.go.
func RegisterDefaults(fn func(*Registry)) {
	defaultsMu.Lock()
	defer defaultsMu.Unlock()
	defaultRegistrars = append(defaultRegistrars, fn)
}

// NewEmptyRegistry creates a Registry with no actions registered.
func NewEmptyRegistry() *Registry {
	return &Registry{
		byName: map[string]Action{},
		byMCP:  map[string]Action{},
	}
}

// NewRegistry creates a Registry populated with all default domain actions.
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

// Register adds an Action to the Registry. Panics on duplicate or invalid names during init.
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

// Get looks up an Action by canonical name OR MCP tool name.
func (r *Registry) Get(name string) (Action, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if a, ok := r.byName[name]; ok {
		return a, true
	}
	a, ok := r.byMCP[name]
	return a, ok
}

// GetByMCP looks up an Action strictly by MCP tool name.
func (r *Registry) GetByMCP(mcpName string) (Action, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a, ok := r.byMCP[mcpName]
	return a, ok
}

// List returns all registered Actions sorted by canonical Name.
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

// Specs returns sorted ActionSpecs for all registered Actions.
func (r *Registry) Specs() []ActionSpec {
	actions := r.List()
	out := make([]ActionSpec, 0, len(actions))
	for _, a := range actions {
		out = append(out, a.Spec())
	}
	return out
}

// Execute runs an Action by canonical name or MCP name, resolving default LibraryID
// when needed and invoking env.OnChange if the result carries non-empty Changes.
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
