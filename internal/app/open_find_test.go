package app

import "testing"

func TestFlowReaderFindOnOpen(t *testing.T) {
	needsWP(t, "WP-3c", "flowReader 与 flowReaderOpts 夹具")
}

func TestNativeReaderFindOnOpen(t *testing.T) {
	needsWP(t, "WP-3a", "nativeReader")
}
