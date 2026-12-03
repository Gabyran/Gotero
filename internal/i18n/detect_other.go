//go:build !darwin && !windows

package i18n

func detectPlatformLocale() string {
	return ""
}
