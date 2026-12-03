package platform

import (
	"os"
	"path/filepath"
	"time"
)

const (
	windowsRemoveAttempts = 8
	windowsRemoveDelay    = 120 * time.Millisecond
)

func Remove(goos, path string) error {
	err := removeOnce(path)
	if err == nil || os.IsNotExist(err) {
		return nil
	}
	if Normalize(goos) != Windows {
		return err
	}
	for i := 1; i < windowsRemoveAttempts; i++ {
		time.Sleep(windowsRemoveDelay)
		if err = removeOnce(path); err == nil || os.IsNotExist(err) {
			return nil
		}
	}
	return err
}

func removeOnce(path string) error {
	if info, err := os.Lstat(path); err == nil && info.Mode()&0o200 == 0 {
		os.Chmod(path, info.Mode()|0o200)
	}
	return os.Remove(path)
}

func RemoveAll(goos, path string) error {
	err := os.RemoveAll(path)
	if err == nil || os.IsNotExist(err) {
		return nil
	}
	if Normalize(goos) != Windows {
		return err
	}
	for i := 1; i < windowsRemoveAttempts; i++ {
		time.Sleep(windowsRemoveDelay)
		makeWritable(path)
		if err = os.RemoveAll(path); err == nil || os.IsNotExist(err) {
			return nil
		}
	}
	return err
}

func makeWritable(root string) {
	filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.Mode()&0o200 == 0 {
			os.Chmod(path, info.Mode()|0o200)
		}
		return nil
	})
}
