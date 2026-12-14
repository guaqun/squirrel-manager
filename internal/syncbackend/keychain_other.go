//go:build !darwin

package syncbackend

func keychainSet(_, _ string) error {
	return nil
}

func keychainGet(_ string) string {
	return ""
}
