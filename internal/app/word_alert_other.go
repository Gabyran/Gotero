//go:build !darwin && !windows

package app

import (
	"errors"

	"gotero/internal/wordint"
)

const wordAutomationSettingsURL = ""

func wordAlertFor(err error) wordAlertContent {
	return wordAlertOther(err)
}

func wordAlertNeeded(err error) bool {
	var unshown *wordint.UnshownError
	return errors.As(err, &unshown)
}
