package instance

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestPushPop(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "incoming")
	if err := Push(dir, []string{"a.csl"}); err != nil {
		t.Fatal(err)
	}
	if err := Push(dir, []string{"b.csl", "c.csl"}); err != nil {
		t.Fatal(err)
	}
	got := Pop(dir)
	if len(got) != 2 {
		t.Fatalf("got %v", got)
	}
	var seen []string
	for _, args := range got {
		seen = append(seen, args...)
	}
	if !reflect.DeepEqual(seen, []string{"a.csl", "b.csl", "c.csl"}) && !reflect.DeepEqual(seen, []string{"b.csl", "c.csl", "a.csl"}) {
		t.Fatalf("got %v", got)
	}
	if again := Pop(dir); len(again) != 0 {
		t.Fatalf("messages read twice: %v", again)
	}
}

func TestPopWithoutDir(t *testing.T) {
	if got := Pop(filepath.Join(t.TempDir(), "missing")); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestPopSkipsBrokenMessages(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "msg-00.json"), []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "msg-01.json"), []byte(`{"args":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Push(dir, []string{"ok.csl"}); err != nil {
		t.Fatal(err)
	}
	got := Pop(dir)
	if len(got) != 1 || len(got[0]) != 1 || got[0][0] != "ok.csl" {
		t.Fatalf("got %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "msg-00.json")); !os.IsNotExist(err) {
		t.Error("a broken message was kept")
	}
}
