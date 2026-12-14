//go:build !darwin

package rime

func detectInputSourceViaCarbonTIS() (InputSourceStatus, bool) {
	return InputSourceStatus{}, false
}

// CurrentInputSourceID returns the currently active keyboard input source ID (macOS only).
func CurrentInputSourceID() string {
	return ""
}

// SelectInputSourceByID switches the active keyboard input source (macOS only).
func SelectInputSourceByID(_ string) bool {
	return false
}

func postImmediateSquirrelReloadNotification() {}

func postImmediateSquirrelSyncNotification() {}

// BeginNoAppNapActivity is a no-op on non-macOS platforms.
func BeginNoAppNapActivity(_ string) func() {
	return func() {}
}
