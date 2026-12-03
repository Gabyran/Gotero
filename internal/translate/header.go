package translate

import (
	"bytes"
	"io"
	"os"
)

const headerSize = 16 << 10

func readHeader(path string, buf []byte) (string, bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return "", false
	}
	if match, ok := findHeader(buf[:n]); ok {
		return match, true
	}
	if n < len(buf) {
		return "", false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return findHeader(data)
}

func findHeader(data []byte) (string, bool) {
	idx := bytes.Index(data, []byte(`"lastUpdated"`))
	if idx == -1 {
		return "", false
	}
	end := idx + 50
	if end > len(data) {
		end = len(data)
	}
	loc := headerRe.FindIndex(data[:end])
	if loc == nil {
		return "", false
	}
	return string(data[loc[0]:loc[1]]), true
}
