package sync

import (
	"encoding/json"
	"strings"
	"testing"
)

func testMap(t *testing.T, s string) map[string]any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		t.Fatalf("decode %s: %v", s, err)
	}
	return m
}

func changesByField(changes []Change, field string) []Change {
	var out []Change
	for _, c := range changes {
		if c.Field == field {
			out = append(out, c)
		}
	}
	return out
}

func TestReconcileNonItemAutoRemote(t *testing.T) {
	original := testMap(t, `{"key":"BBBB2222","version":1,"name":"A"}`)
	local := testMap(t, `{"key":"BBBB2222","version":1,"name":"Local"}`)
	remote := testMap(t, `{"key":"BBBB2222","version":2,"name":"Remote"}`)
	res := Reconcile(TypeCollection, original, local, remote, nil)
	if len(res.Conflicts) != 0 {
		t.Fatalf("conflicts = %#v", res.Conflicts)
	}
	ApplyChanges(local, res.Changes)
	if local["name"] != "Remote" {
		t.Fatalf("name = %v", local["name"])
	}
}

func TestReconcileLastRead(t *testing.T) {
	original := testMap(t, `{"key":"AAAA1111","version":1,"itemType":"attachment","lastRead":100}`)
	local := testMap(t, `{"key":"AAAA1111","version":1,"itemType":"attachment","lastRead":200}`)
	remote := testMap(t, `{"key":"AAAA1111","version":2,"itemType":"attachment","lastRead":150}`)
	res := Reconcile(TypeItem, original, local, remote, nil)
	if len(res.Conflicts) != 0 || len(res.Changes) != 0 {
		t.Fatalf("res = %#v", res)
	}
	if !res.LocalChanged {
		t.Fatalf("expected localChanged for newer lastRead")
	}
}

func TestReconcileWithoutCache(t *testing.T) {
	current := testMap(t, `{"key":"AAAA1111","version":1,"itemType":"book","title":"T","tags":[{"tag":"x"}]}`)
	remote := testMap(t, `{"key":"AAAA1111","version":2,"itemType":"book","title":"T2","tags":[{"tag":"x"},{"tag":"y"}]}`)
	res := Reconcile(TypeItem, nil, current, remote, nil)
	if len(res.Conflicts) != 1 || res.Conflicts[0].Local.Field != "title" {
		t.Fatalf("conflicts = %#v", res.Conflicts)
	}
	if len(res.Changes) != 1 || res.Changes[0].Field != "tags" {
		t.Fatalf("changes = %#v", res.Changes)
	}
}
