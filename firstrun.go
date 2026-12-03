package main

import (
	"os"
	"path/filepath"

	"gotero/internal/store"
)

func prepareLibrary(dir string) (bool, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	path := filepath.Join(dir, "gotero.db")
	_, statErr := os.Stat(path)
	created := os.IsNotExist(statErr)
	st, err := store.Open(path)
	if err != nil {
		return created, err
	}
	return created, st.Close()
}
