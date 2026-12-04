package modelmgr

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

const verifiedSuffix = ".verified.json"

// VerifiedMeta is the Hex-inspired fast-stat verification sidecar stored next
// to model weights so startup checks do not re-hash tens of megabytes on every run.
type VerifiedMeta struct {
	Bytes      int64  `json:"bytes"`
	SHA256     string `json:"sha256"`
	ModifiedNS int64  `json:"modified_ns"`
}

// HashFile computes the streaming SHA-256 hex digest and byte size of path.
func HashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// VerifyModelFile validates a model weight file against expectedSHA256.
// When writeCache is true, it uses and refreshes a `<path>.verified.json`
// fast-stat sidecar (size + mtime_ns + sha256).
func VerifyModelFile(path, expectedSHA256 string, expectedBytes int64, writeCache bool) (bool, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	if !fi.Mode().IsRegular() {
		return false, fmt.Errorf("modelmgr: %s is not a regular file", path)
	}
	if expectedBytes > 0 && fi.Size() != expectedBytes {
		return false, nil
	}
	expected := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if expected == "" {
		return true, nil
	}

	// Fast-stat check via sidecar cache.
	if meta, err := readVerifiedMeta(path + verifiedSuffix); err == nil {
		if meta.Bytes == fi.Size() &&
			meta.ModifiedNS == fi.ModTime().UnixNano() &&
			strings.EqualFold(meta.SHA256, expected) {
			return true, nil
		}
	}

	got, size, err := HashFile(path)
	if err != nil {
		return false, err
	}
	if !strings.EqualFold(got, expected) {
		return false, nil
	}
	if writeCache {
		_ = writeVerifiedMeta(path+verifiedSuffix, VerifiedMeta{
			Bytes:      size,
			SHA256:     got,
			ModifiedNS: fi.ModTime().UnixNano(),
		})
	}
	return true, nil
}

// VerifyExecutable always computes a full streaming SHA-256 over executable
// code (.dylib/.dll/.so), never trusting mtime caches (ADR-0006 P0 security rule).
func VerifyExecutable(path, expectedSHA256 string) (bool, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	if !fi.Mode().IsRegular() {
		return false, fmt.Errorf("modelmgr: %s is not a regular file", path)
	}
	expected := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if expected == "" {
		return false, fmt.Errorf("modelmgr: executable %s requires an explicit sha256", path)
	}
	got, _, err := HashFile(path)
	if err != nil {
		return false, err
	}
	return strings.EqualFold(got, expected), nil
}

func readVerifiedMeta(path string) (VerifiedMeta, error) {
	var m VerifiedMeta
	b, err := os.ReadFile(path)
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return m, err
	}
	return m, nil
}

func writeVerifiedMeta(path string, m VerifiedMeta) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
