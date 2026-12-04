package ops

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestRegistryExecuteAndChangeSet(t *testing.T) {
	reg := NewEmptyRegistry()
	reg.Register(Action{
		Name:        "demo.echo",
		MCPName:     "echo_demo",
		Description: "Echo input",
		Access:      AccessWrite,
		InputSchema: ObjectSchema(map[string]any{"text": StringProp("text")}, "text"),
		Run: func(ctx context.Context, env *Env, raw json.RawMessage) (Result, error) {
			var in struct {
				Text string `json:"text"`
			}
			if err := DecodeArgs(raw, &in); err != nil {
				return Result{}, err
			}
			return Result{
				Data:    map[string]any{"echo": in.Text},
				Changes: ChangeSet{LibraryDirty: true, ItemKeys: []string{"ABCD1234"}},
			}, nil
		},
	})

	var gotCS ChangeSet
	env := &Env{OnChange: func(cs ChangeSet) { gotCS = cs }}
	res, err := reg.Execute(context.Background(), env, "echo_demo", json.RawMessage(`{"text":"hello"}`))
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !gotCS.LibraryDirty || len(gotCS.ItemKeys) != 1 || gotCS.ItemKeys[0] != "ABCD1234" {
		t.Fatalf("unexpected changeset: %+v", gotCS)
	}
	m, _ := res.Data.(map[string]any)
	if m["echo"] != "hello" {
		t.Fatalf("unexpected data: %+v", res.Data)
	}

	if _, err := reg.Execute(context.Background(), env, "missing.action", nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if ErrorCode(ErrConfirmationRequired) != "confirmation_required" {
		t.Fatalf("unexpected error code: %s", ErrorCode(ErrConfirmationRequired))
	}
}

func TestChangeSetMerge(t *testing.T) {
	var a ChangeSet
	if !a.IsEmpty() {
		t.Fatal("zero ChangeSet must be empty")
	}
	a.Merge(ChangeSet{LibraryDirty: true, ItemKeys: []string{"K1", "K2"}})
	a.Merge(ChangeSet{ItemKeys: []string{"K2", "K3"}, PDFRewrittenKeys: []string{"ATT1"}})
	if a.IsEmpty() {
		t.Fatal("merged ChangeSet must not be empty")
	}
	if len(a.ItemKeys) != 3 || len(a.PDFRewrittenKeys) != 1 {
		t.Fatalf("unexpected merge result: %+v", a)
	}
}
