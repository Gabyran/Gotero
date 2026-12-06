//go:build !darwin

package app

import "github.com/egoist/mygo"

func platformConfigureTray(_ *mygo.Tray, _ func(visible bool)) func() {
	return nil
}

func platformTrayVisible(t *mygo.Tray) bool {
	return t != nil
}

func platformSetTrayVisible(_ *mygo.Tray, _ bool) bool {
	return false
}
