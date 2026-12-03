package app

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultLogMaxBytes   int64 = 2 * 1024 * 1024
	defaultLogMaxFiles         = 5
	defaultCrashMaxFiles       = 5
	runtimeLogName             = "gotero.log"
	crashLogPrefix             = "crash-"
	crashLogSuffix             = ".log"
	maxDiagLogTailLines        = 200
	maxDiagCrashReports        = 3
	maxDiagCrashBytes          = 8192
)

const secretKeyPattern = `password|passwd|pass|secret|client_secret|clientSecret|secret_key|secretKey|private_key|privateKey|api_key|apiKey|apikey|api_secret|apiSecret|access_token|accessToken|refresh_token|refreshToken|id_token|idToken|auth_token|authToken|session_token|sessionToken|bearer_token|bearerToken|token|x-api-key|x-auth-token|app_secret|appSecret|app_key|appKey|master_key|masterKey|encryption_key|encryptionKey|credential|credentials|authorization`

var (
	diagURLUserInfoRe      = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^\s"'<>/@]+(?:@[^\s"'<>/@:]+)?):([^/@\s"'<>]+)@`)
	diagAuthBearerRe       = regexp.MustCompile(`(?i)\b(authorization\s*[:=]\s*bearer\s+["']?)([^\s,"';\r\n\}]+)(["']?)`)
	diagAuthBasicRe        = regexp.MustCompile(`(?i)\b(authorization\s*[:=]\s*basic\s+["']?)([^\s,"';\r\n\}]+)(["']?)`)
	diagBearerTokenRe      = regexp.MustCompile(`(?i)\b(bearer\s+)([A-Za-z0-9._~+/=-]{4,})`)
	diagBasicTokenRe       = regexp.MustCompile(`(?i)\b(basic\s+)([A-Za-z0-9+/=]{4,})`)
	diagCookieRe           = regexp.MustCompile(`(?i)\b((?:set-)?cookie\s*[:=]\s*)([^\r\n]+)`)
	diagJSONSecretRe       = regexp.MustCompile(`(?i)("(?:` + secretKeyPattern + `)"\s*:\s*")((?:\\.|[^"\\])+)(")`)
	diagDoubleQuotedKVRe   = regexp.MustCompile(`(?i)\b((?:` + secretKeyPattern + `)\s*[:=]\s*")((?:\\.|[^"\\])+)(")`)
	diagSingleQuotedKVRe   = regexp.MustCompile(`(?i)\b((?:` + secretKeyPattern + `)\s*[:=]\s*')((?:\\.|[^'\\])+)(')`)
	diagUnquotedKVSecretRe = regexp.MustCompile(`(?i)\b(` + secretKeyPattern + `)(\s*[:=]\s*)([^\s,&;"'\r\n\]\}]+)`)
)

func logsDir(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "logs")
}

// redactDiagnostics masks credentials, tokens, passwords, and secrets from diagnostic text.
func redactDiagnostics(text string) string {
	if text == "" {
		return ""
	}
	out := diagURLUserInfoRe.ReplaceAllString(text, "${1}:***@")
	out = diagAuthBearerRe.ReplaceAllString(out, "${1}***${3}")
	out = diagAuthBasicRe.ReplaceAllString(out, "${1}***${3}")
	out = diagBearerTokenRe.ReplaceAllString(out, "${1}***")
	out = diagBasicTokenRe.ReplaceAllStringFunc(out, func(m string) string {
		parts := diagBasicTokenRe.FindStringSubmatch(m)
		if len(parts) != 3 {
			return m
		}
		if !looksLikeEncodedSecret(parts[2]) {
			return m
		}
		return parts[1] + "***"
	})
	out = diagCookieRe.ReplaceAllString(out, "${1}***")
	out = diagJSONSecretRe.ReplaceAllString(out, "${1}***${3}")
	out = diagDoubleQuotedKVRe.ReplaceAllString(out, "${1}***${3}")
	out = diagSingleQuotedKVRe.ReplaceAllString(out, "${1}***${3}")
	out = diagUnquotedKVSecretRe.ReplaceAllStringFunc(out, func(m string) string {
		parts := diagUnquotedKVSecretRe.FindStringSubmatch(m)
		if len(parts) != 4 {
			return m
		}
		key, sep, val := parts[1], parts[2], parts[3]
		if strings.EqualFold(key, "authorization") && (strings.EqualFold(val, "bearer") || strings.EqualFold(val, "basic")) {
			return m
		}
		return key + sep + "***"
	})
	return out
}

func looksLikeEncodedSecret(val string) bool {
	if val == "***" || len(val) >= 8 {
		return true
	}
	var hasUpper, hasLower bool
	for _, r := range val {
		switch {
		case r >= '0' && r <= '9', r == '=', r == '+', r == '/':
			return true
		case r >= 'A' && r <= 'Z':
			hasUpper = true
		case r >= 'a' && r <= 'z':
			hasLower = true
		}
	}
	return hasUpper && hasLower
}

type rotatingLog struct {
	mu       sync.Mutex
	dir      string
	maxBytes int64
	maxFiles int
}

func newRotatingLog(dir string, maxBytes int64, maxFiles int) *rotatingLog {
	return &rotatingLog{
		dir:      strings.TrimSpace(dir),
		maxBytes: maxBytes,
		maxFiles: maxFiles,
	}
}

func (l *rotatingLog) effectiveMaxBytes() int64 {
	if l.maxBytes > 0 {
		return l.maxBytes
	}
	return defaultLogMaxBytes
}

func (l *rotatingLog) effectiveMaxFiles() int {
	if l.maxFiles >= 0 {
		return l.maxFiles
	}
	return defaultLogMaxFiles
}

func (l *rotatingLog) writeLine(line string) error {
	if l == nil || strings.TrimSpace(l.dir) == "" {
		return nil
	}
	logs := logsDir(l.dir)
	entry := redactDiagnostics(strings.TrimRight(line, "\r\n")) + "\n"

	l.mu.Lock()
	defer l.mu.Unlock()

	if err := os.MkdirAll(logs, 0o755); err != nil {
		return err
	}
	logPath := filepath.Join(logs, runtimeLogName)
	if info, err := os.Stat(logPath); err == nil {
		if info.Size() > 0 && info.Size()+int64(len(entry)) > l.effectiveMaxBytes() {
			if err := l.rotateLocked(logs); err != nil {
				return err
			}
		}
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	_, wErr := f.WriteString(entry)
	cErr := f.Close()
	if wErr != nil {
		return wErr
	}
	return cErr
}

func (l *rotatingLog) rotateLocked(logs string) error {
	keep := l.effectiveMaxFiles()
	entries, err := os.ReadDir(logs)
	if err == nil {
		prefix := runtimeLogName + "."
		for _, e := range entries {
			if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) {
				continue
			}
			n, convErr := strconv.Atoi(strings.TrimPrefix(e.Name(), prefix))
			if convErr == nil && n >= keep {
				_ = os.Remove(filepath.Join(logs, e.Name()))
			}
		}
	}
	logPath := filepath.Join(logs, runtimeLogName)
	if keep <= 0 {
		_ = os.Remove(logPath)
		return nil
	}
	for i := keep; i >= 2; i-- {
		src := filepath.Join(logs, fmt.Sprintf("%s.%d", runtimeLogName, i-1))
		dst := filepath.Join(logs, fmt.Sprintf("%s.%d", runtimeLogName, i))
		if _, err := os.Stat(src); err == nil {
			_ = os.Remove(dst)
			if err := os.Rename(src, dst); err != nil {
				return err
			}
		}
	}
	if _, err := os.Stat(logPath); err == nil {
		dst := filepath.Join(logs, runtimeLogName+".1")
		_ = os.Remove(dst)
		if err := os.Rename(logPath, dst); err != nil {
			return err
		}
	}
	return nil
}

func writeCrashReport(dir string, r any, stack []byte) (string, error) {
	logs := logsDir(dir)
	if logs == "" {
		return "", fmt.Errorf("crash report: empty data directory")
	}
	if err := os.MkdirAll(logs, 0o755); err != nil {
		return "", err
	}
	if len(stack) == 0 {
		stack = debug.Stack()
	}
	now := time.Now().UTC()
	path := uniqueCrashPath(logs, now)
	var b strings.Builder
	fmt.Fprintf(&b, "time: %s\n", now.Format(time.RFC3339Nano))
	fmt.Fprintf(&b, "version: %s\n", appVersion())
	fmt.Fprintf(&b, "os: %s/%s\n", runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(&b, "go: %s\n", runtime.Version())
	fmt.Fprintf(&b, "panic: %v\n\n", r)
	b.WriteString("stack:\n")
	b.Write(stack)
	if !strings.HasSuffix(b.String(), "\n") {
		b.WriteByte('\n')
	}

	content := redactDiagnostics(b.String())
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		return "", err
	}
	pruneCrashReports(logs, defaultCrashMaxFiles)
	_ = newRotatingLog(dir, defaultLogMaxBytes, defaultLogMaxFiles).writeLine(
		fmt.Sprintf("%s CRASH panic=%v report=%s", now.Format(time.RFC3339), r, filepath.Base(path)),
	)
	return path, nil
}

func uniqueCrashPath(logs string, now time.Time) string {
	base := crashLogPrefix + now.Format("20060102-150405.000000")
	path := filepath.Join(logs, base+crashLogSuffix)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}
	for i := 1; i < 1000; i++ {
		cand := filepath.Join(logs, fmt.Sprintf("%s-%d%s", base, i, crashLogSuffix))
		if _, err := os.Stat(cand); os.IsNotExist(err) {
			return cand
		}
	}
	return path
}

func listCrashReports(logs string) []string {
	entries, err := os.ReadDir(logs)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, crashLogPrefix) && strings.HasSuffix(name, crashLogSuffix) {
			names = append(names, name)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	return names
}

func pruneCrashReports(logs string, maxFiles int) {
	if maxFiles < 0 {
		return
	}
	names := listCrashReports(logs)
	for i := maxFiles; i < len(names); i++ {
		_ = os.Remove(filepath.Join(logs, names[i]))
	}
}

func exportDiagnostics(dir string, extraLines []string) (string, error) {
	var b strings.Builder
	now := time.Now().UTC()
	b.WriteString("=== Gotero 脱敏诊断日志 ===\n")
	fmt.Fprintf(&b, "导出时间: %s\n", now.Format(time.RFC3339))
	fmt.Fprintf(&b, "版本: %s\n", appVersion())
	fmt.Fprintf(&b, "系统架构: %s/%s\n", runtime.GOOS, runtime.GOARCH)
	fmt.Fprintf(&b, "Go 运行时: %s\n", runtime.Version())

	b.WriteString("\n--- 实时调试输出 ---\n")
	if len(extraLines) == 0 {
		b.WriteString("(无)\n")
	} else {
		start := 0
		if len(extraLines) > maxDiagLogTailLines {
			start = len(extraLines) - maxDiagLogTailLines
		}
		for _, line := range extraLines[start:] {
			b.WriteString(strings.TrimRight(line, "\r\n"))
			b.WriteByte('\n')
		}
	}

	logs := logsDir(dir)
	b.WriteString("\n--- 最近运行日志 (gotero.log) ---\n")
	if tail := readRecentRuntimeLogs(logs, maxDiagLogTailLines); len(tail) == 0 {
		b.WriteString("(无日志文件)\n")
	} else {
		for _, line := range tail {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}

	b.WriteString("\n--- 最近崩溃记录 ---\n")
	crashes := listCrashReports(logs)
	if len(crashes) == 0 {
		b.WriteString("(无崩溃记录)\n")
	} else {
		limit := maxDiagCrashReports
		if len(crashes) < limit {
			limit = len(crashes)
		}
		for _, name := range crashes[:limit] {
			fmt.Fprintf(&b, "[%s]\n", name)
			raw, err := os.ReadFile(filepath.Join(logs, name))
			if err != nil {
				fmt.Fprintf(&b, "(读取失败: %v)\n", err)
				continue
			}
			text := string(raw)
			if len(text) > maxDiagCrashBytes {
				text = text[:maxDiagCrashBytes] + "\n...(已截断)"
			}
			b.WriteString(strings.TrimRight(text, "\r\n"))
			b.WriteString("\n\n")
		}
	}

	return redactDiagnostics(b.String()), nil
}

func readRecentRuntimeLogs(logs string, maxLines int) []string {
	if logs == "" || maxLines <= 0 {
		return nil
	}
	var lines []string
	for _, name := range []string{runtimeLogName + ".1", runtimeLogName} {
		raw, err := os.ReadFile(filepath.Join(logs, name))
		if err != nil || len(raw) == 0 {
			continue
		}
		for _, line := range strings.Split(strings.TrimRight(string(raw), "\r\n"), "\n") {
			if line != "" {
				lines = append(lines, line)
			}
		}
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return lines
}

func recoverAndWriteCrash(dir string) {
	if r := recover(); r != nil {
		_, _ = writeCrashReport(dir, r, debug.Stack())
	}
}
