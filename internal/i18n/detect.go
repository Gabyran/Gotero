package i18n

import (
	"os"
	"strings"
)

// systemLocaleFn can be overridden in tests.
var systemLocaleFn = detectSystemLocale

// DetectSystemLocale returns the best-effort OS locale tag (e.g. "en-US", "zh-Hans-CN").
func DetectSystemLocale() string {
	return systemLocaleFn()
}

func detectSystemLocale() string {
	if v := strings.TrimSpace(os.Getenv("GOTERO_LANG")); v != "" {
		return v
	}
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := usableEnvLocale(os.Getenv(key)); v != "" {
			return v
		}
	}
	if v := detectPlatformLocale(); v != "" {
		return v
	}
	if v := strings.TrimSpace(os.Getenv("LANGUAGE")); v != "" {
		for _, part := range strings.Split(v, ":") {
			if u := usableEnvLocale(part); u != "" {
				return u
			}
		}
	}
	return ""
}

func usableEnvLocale(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	base := s
	if i := strings.IndexAny(base, ".@"); i >= 0 {
		base = base[:i]
	}
	if strings.EqualFold(base, "c") || strings.EqualFold(base, "posix") {
		return ""
	}
	return s
}

// parseAppleLanguages extracts the primary language tag from `defaults read -g AppleLanguages` output.
func parseAppleLanguages(out string) string {
	for _, line := range strings.Split(out, "\n") {
		s := strings.TrimSpace(line)
		if s == "" || s == "(" || s == ")" {
			continue
		}
		s = strings.TrimRight(s, ",")
		s = strings.Trim(s, `"`)
		s = strings.TrimSpace(s)
		if s != "" {
			return s
		}
	}
	return ""
}
