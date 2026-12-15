//go:build !darwin

package rime

type ResolvedAppMeta struct {
	BundleID string
	Name     string
	AppPath  string
	IconPNG  []byte
}

func ResolveAppMeta(bundleID string) ResolvedAppMeta {
	return ResolvedAppMeta{BundleID: bundleID}
}
