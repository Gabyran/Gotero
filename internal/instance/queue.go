package instance

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Message struct {
	Args []string `json:"args"`
}

func Push(dir string, args []string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.Marshal(Message{Args: args})
	if err != nil {
		return err
	}
	var suffix [6]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return err
	}
	name := "msg-" + hex.EncodeToString(suffix[:]) + ".json"
	return os.WriteFile(filepath.Join(dir, name), raw, 0o644)
}

func Pop(dir string) [][]string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Strings(names)
	var out [][]string
	for _, name := range names {
		path := filepath.Join(dir, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		os.Remove(path)
		var m Message
		if json.Unmarshal(raw, &m) != nil || len(m.Args) == 0 {
			continue
		}
		out = append(out, m.Args)
	}
	return out
}
