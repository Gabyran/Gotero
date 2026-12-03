//go:build !darwin && !windows

package wordint

import "errors"

func NewDylibOpener(libPath string) (Opener, error) {
	return nil, errors.New("wordint: Word integration is only available on macOS")
}
