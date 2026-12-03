//go:build !darwin

package i18n

func detectPlatformLocale() string {
	return ""
}
