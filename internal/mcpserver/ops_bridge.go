package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"gotero/internal/ops"
)

const maxOpsBodyBytes = 32 << 20

// AccessPolicy decides whether an Action with the given Access level is exposed and callable.
type AccessPolicy func(ops.Access) bool

// ReadOnlyPolicy allows only ops.AccessRead actions.
func ReadOnlyPolicy() AccessPolicy {
	return func(access ops.Access) bool {
		return access == ops.AccessRead
	}
}

// ReadWritePolicy allows ops.AccessRead, ops.AccessWrite, and ops.AccessDestructive actions.
func ReadWritePolicy() AccessPolicy {
	return func(access ops.Access) bool {
		switch access {
		case ops.AccessRead, ops.AccessWrite, ops.AccessDestructive:
			return true
		default:
			return false
		}
	}
}

// OpsExecutor executes an ops Action by canonical name with raw JSON arguments.
type OpsExecutor func(ctx context.Context, action string, args json.RawMessage) (any, error)

// LocalOpsExecutor executes actions in-process against reg using the ops.Env returned by envFn.
func LocalOpsExecutor(reg *ops.Registry, envFn func() *ops.Env) OpsExecutor {
	if reg == nil {
		reg = ops.NewRegistry()
	}
	return func(ctx context.Context, action string, args json.RawMessage) (any, error) {
		var env *ops.Env
		if envFn != nil {
			env = envFn()
		}
		res, err := reg.Execute(ctx, env, action, args)
		if err != nil {
			return nil, err
		}
		return res.Data, nil
	}
}

// NewOpsHandler builds an HTTP MCP handler backed by reg, exec, and dynamic policy evaluation.
// If policy is nil, ReadOnlyPolicy() is used.
func NewOpsHandler(reg *ops.Registry, exec OpsExecutor, policy AccessPolicy) http.Handler {
	disp := newOpsDispatcher(reg, exec, policy)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveRPC(w, r, maxOpsBodyBytes, disp.call)
	})
}

type opsDispatcher struct {
	reg    *ops.Registry
	exec   OpsExecutor
	policy AccessPolicy
}

func newOpsDispatcher(reg *ops.Registry, exec OpsExecutor, policy AccessPolicy) *opsDispatcher {
	if reg == nil {
		reg = ops.NewRegistry()
	}
	if policy == nil {
		policy = ReadOnlyPolicy()
	}
	return &opsDispatcher{
		reg:    reg,
		exec:   exec,
		policy: policy,
	}
}

func (d *opsDispatcher) call(ctx context.Context, req *rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		return handleInitialize(req.Params)
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": d.listTools()}, nil
	case "tools/call":
		return d.callToolRequest(ctx, req.Params)
	default:
		return nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method}
	}
}

func (d *opsDispatcher) listTools() []toolSpec {
	specs := d.reg.Specs()
	tools := make([]toolSpec, 0, len(specs))
	for _, spec := range specs {
		access := spec.Access
		if access == "" {
			access = ops.AccessRead
		}
		if !d.policy(access) {
			continue
		}
		name := spec.MCPName
		if name == "" {
			name = strings.ReplaceAll(spec.Name, ".", "_")
		}
		schema := spec.InputSchema
		if schema == nil {
			schema = objectSchema(map[string]any{})
		}
		tools = append(tools, toolSpec{
			Name:        name,
			Description: spec.Description,
			InputSchema: schema,
		})
	}
	return tools
}

func (d *opsDispatcher) callToolRequest(ctx context.Context, params json.RawMessage) (any, *rpcError) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if e := decodeArgs(params, &p); e != nil {
		return nil, e
	}
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return nil, &rpcError{Code: -32602, Message: "missing tool name"}
	}
	act, ok := d.reg.Get(name)
	if !ok {
		return errorCallResult(fmt.Sprintf("unknown tool: %s", name)), nil
	}
	access := act.Access
	if access == "" {
		access = ops.AccessRead
	}
	if !d.policy(access) {
		return errorCallResult(fmt.Sprintf(
			"write permission is disabled: tool %q (%s) requires %s access (enable mcp.writeEnabled or run in readwrite mode)",
			name, act.Name, access,
		)), nil
	}
	if d.exec == nil {
		return errorCallResult("ops executor is not configured"), nil
	}
	args := bytes.TrimSpace(p.Arguments)
	if len(args) == 0 || string(args) == "null" {
		args = json.RawMessage("{}")
	}
	data, err := d.exec(ctx, act.Name, args)
	if err != nil {
		return errorCallResult(err.Error()), nil
	}
	text, err := json.Marshal(data)
	if err != nil {
		return errorCallResult(err.Error()), nil
	}
	return callResult{Content: []contentBlock{{Type: "text", Text: string(text)}}}, nil
}
