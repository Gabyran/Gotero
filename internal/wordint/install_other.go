//go:build !darwin && !windows

package wordint

func installCheck() InstallState {
	return InstallState{}
}

func installRun() error {
	return errInstallUnsupported
}

func installRemove() error {
	return errInstallUnsupported
}

func installExtractDylib(string) (string, error) {
	return "", errInstallUnsupported
}
