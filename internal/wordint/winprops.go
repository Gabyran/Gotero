package wordint

import (
	"strconv"
	"strings"
)

const (
	winPropPref        = "ZOTERO_PREF"
	winPropChunk       = 255
	winPropMaxChunks   = 4096
	winPropTypeString  = 4
	winPropKindDurable = 1
)

type winPropStore interface {
	Get(name string) (string, bool)
	Set(name, value string) error
	Delete(name string) error
}

func winPropName(base string, index int) string {
	return base + "_" + strconv.Itoa(index)
}

func winPropChunks(data string) []string {
	if data == "" {
		return nil
	}
	runes := []rune(data)
	out := make([]string, 0, len(runes)/winPropChunk+1)
	for len(runes) > 0 {
		n := winPropChunk
		if len(runes) < n {
			n = len(runes)
		}
		out = append(out, string(runes[:n]))
		runes = runes[n:]
	}
	return out
}

func winPropRead(s winPropStore, base string) (string, error) {
	var b strings.Builder
	for i := 1; i <= winPropMaxChunks; i++ {
		v, ok := s.Get(winPropName(base, i))
		if !ok {
			break
		}
		b.WriteString(v)
	}
	return b.String(), nil
}

func winPropWrite(s winPropStore, base, data string) error {
	chunks := winPropChunks(data)
	for i, chunk := range chunks {
		name := winPropName(base, i+1)
		if cur, ok := s.Get(name); ok && cur == chunk {
			continue
		}
		if err := s.Set(name, chunk); err != nil {
			return err
		}
	}
	for i := len(chunks) + 1; i <= winPropMaxChunks; i++ {
		name := winPropName(base, i)
		if _, ok := s.Get(name); !ok {
			break
		}
		if err := s.Delete(name); err != nil {
			return err
		}
	}
	return nil
}
