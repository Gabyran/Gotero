package sync

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	gosync "sync"
	"sync/atomic"
)

// webdavDigestChallenge represents a parsed RFC 2617 / RFC 7616 HTTP Digest
// authentication challenge from a server's WWW-Authenticate header.
type webdavDigestChallenge struct {
	realm     string
	nonce     string
	opaque    string
	qop       string
	algorithm string
	stale     bool
}

// webdavDigestState caches the latest Digest challenge and nonce count across
// shallow copies of WebDAVClient created by Sub().
type webdavDigestState struct {
	mu        gosync.RWMutex
	challenge *webdavDigestChallenge
	nc        atomic.Uint64
}

func (s *webdavDigestState) current() *webdavDigestChallenge {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	ch := s.challenge
	s.mu.RUnlock()
	return ch
}

func (s *webdavDigestState) set(ch *webdavDigestChallenge) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.challenge == nil || ch == nil || s.challenge.nonce != ch.nonce || s.challenge.realm != ch.realm {
		s.nc.Store(0)
	}
	s.challenge = ch
	s.mu.Unlock()
}

func (s *webdavDigestState) nextNC() uint64 {
	if s == nil {
		return 1
	}
	return s.nc.Add(1)
}

// parseDigestChallenge scans WWW-Authenticate header values for a Digest challenge.
func parseDigestChallenge(headers []string) (*webdavDigestChallenge, bool) {
	for _, raw := range headers {
		trimmed := strings.TrimSpace(raw)
		if len(trimmed) < 7 || !strings.EqualFold(trimmed[:7], "digest ") {
			// Also handle comma-combined headers such as "Basic realm=..., Digest realm=..."
			idx := findDigestScheme(trimmed)
			if idx < 0 {
				continue
			}
			trimmed = trimmed[idx:]
		}
		params := parseAuthParams(trimmed[7:])
		realm := params["realm"]
		nonce := params["nonce"]
		if realm == "" || nonce == "" {
			continue
		}
		qop := selectDigestQop(params["qop"])
		if params["qop"] != "" && qop == "" {
			// Server advertised only unsupported qop (e.g. auth-int only).
			continue
		}
		alg := strings.ToUpper(strings.TrimSpace(params["algorithm"]))
		if alg == "" {
			alg = "MD5"
		}
		if _, ok := digestHashFunc(alg); !ok {
			continue
		}
		return &webdavDigestChallenge{
			realm:     realm,
			nonce:     nonce,
			opaque:    params["opaque"],
			qop:       qop,
			algorithm: alg,
			stale:     strings.EqualFold(strings.TrimSpace(params["stale"]), "true"),
		}, true
	}
	return nil, false
}

func findDigestScheme(s string) int {
	lower := strings.ToLower(s)
	inQuote := false
	for i := 0; i+7 <= len(s); i++ {
		if s[i] == '"' && (i == 0 || s[i-1] != '\\') {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if lower[i:i+7] == "digest " && (i == 0 || s[i-1] == ',' || s[i-1] == ' ' || s[i-1] == '\t') {
			return i
		}
	}
	return -1
}

// parseAuthParams parses key=value / key="value" parameters from an HTTP auth header.
func parseAuthParams(s string) map[string]string {
	out := make(map[string]string)
	i := 0
	n := len(s)
	for i < n {
		for i < n && (s[i] == ' ' || s[i] == '\t' || s[i] == ',') {
			i++
		}
		if i >= n {
			break
		}
		keyStart := i
		for i < n && s[i] != '=' && s[i] != ',' && s[i] != ' ' && s[i] != '\t' {
			i++
		}
		key := strings.ToLower(strings.TrimSpace(s[keyStart:i]))
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= n || s[i] != '=' {
			// Skip unexpected token (e.g. another auth scheme following).
			break
		}
		i++ // skip '='
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		var val string
		if i < n && s[i] == '"' {
			i++ // skip opening quote
			var sb strings.Builder
			for i < n {
				if s[i] == '\\' && i+1 < n {
					sb.WriteByte(s[i+1])
					i += 2
					continue
				}
				if s[i] == '"' {
					i++
					break
				}
				sb.WriteByte(s[i])
				i++
			}
			val = sb.String()
		} else {
			valStart := i
			for i < n && s[i] != ',' {
				i++
			}
			val = strings.TrimSpace(s[valStart:i])
		}
		if key != "" {
			out[key] = val
		}
	}
	return out
}

func selectDigestQop(raw string) string {
	for _, part := range strings.Split(raw, ",") {
		if strings.EqualFold(strings.TrimSpace(part), "auth") {
			return "auth"
		}
	}
	return ""
}

func digestHashFunc(alg string) (func(string) string, bool) {
	switch strings.ToUpper(strings.TrimSpace(alg)) {
	case "", "MD5", "MD5-SESS":
		return func(s string) string {
			sum := md5.Sum([]byte(s))
			return hex.EncodeToString(sum[:])
		}, true
	case "SHA-256", "SHA-256-SESS":
		return func(s string) string {
			sum := sha256.Sum256([]byte(s))
			return hex.EncodeToString(sum[:])
		}, true
	case "SHA-512-256", "SHA-512-256-SESS":
		return func(s string) string {
			sum := sha512.Sum512_256([]byte(s))
			return hex.EncodeToString(sum[:])
		}, true
	default:
		return nil, false
	}
}

func randomDigestCNonce() string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "0a4f113b"
	}
	return hex.EncodeToString(b[:])
}

func quoteAuthVal(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

func (c *webdavDigestChallenge) authorize(req *http.Request, username, password string, nc uint64, cnonce string) (string, error) {
	hashFn, ok := digestHashFunc(c.algorithm)
	if !ok {
		return "", fmt.Errorf("sync: unsupported digest algorithm %q", c.algorithm)
	}
	if cnonce == "" {
		cnonce = randomDigestCNonce()
	}
	uri := req.URL.RequestURI()
	if uri == "" {
		uri = "/"
	}

	ha1 := hashFn(username + ":" + c.realm + ":" + password)
	if strings.HasSuffix(strings.ToUpper(c.algorithm), "-SESS") {
		ha1 = hashFn(ha1 + ":" + c.nonce + ":" + cnonce)
	}
	ha2 := hashFn(req.Method + ":" + uri)

	var response string
	ncHex := fmt.Sprintf("%08x", nc)
	if c.qop == "auth" {
		response = hashFn(ha1 + ":" + c.nonce + ":" + ncHex + ":" + cnonce + ":auth:" + ha2)
	} else {
		response = hashFn(ha1 + ":" + c.nonce + ":" + ha2)
	}

	parts := []string{
		"username=" + quoteAuthVal(username),
		"realm=" + quoteAuthVal(c.realm),
		"nonce=" + quoteAuthVal(c.nonce),
		"uri=" + quoteAuthVal(uri),
		"response=" + quoteAuthVal(response),
	}
	if c.algorithm != "" {
		parts = append(parts, "algorithm="+c.algorithm)
	}
	if c.opaque != "" {
		parts = append(parts, "opaque="+quoteAuthVal(c.opaque))
	}
	if c.qop == "auth" {
		parts = append(parts, "qop=auth", "nc="+ncHex, "cnonce="+quoteAuthVal(cnonce))
	}
	return "Digest " + strings.Join(parts, ", "), nil
}
