//go:build darwin

package i18n

import (
	"context"
	"os/exec"
	"sync"
	"time"
)

var (
	darwinLocaleOnce sync.Once
	darwinLocaleVal  string
)

func detectPlatformLocale() string {
	darwinLocaleOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		out, err := exec.CommandContext(ctx, "defaults", "read", "-g", "AppleLanguages").Output()
		if err != nil {
			return
		}
		darwinLocaleVal = parseAppleLanguages(string(out))
	})
	return darwinLocaleVal
}
