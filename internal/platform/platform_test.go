package platform

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"squirrel-manager/internal/rime"
)

func TestCurrentPlatformContract(t *testing.T) {
	p := Current()
	if p == nil {
		t.Fatalf("Current() returned nil")
	}
	if p.Name() != "darwin" {
		t.Errorf("Name() = %q, want darwin", p.Name())
	}

	paths := p.DefaultPaths()
	if paths.RimeDir == "" || paths.AppDir == "" || paths.SquirrelApp == "" {
		t.Errorf("DefaultPaths() returned incomplete paths: %+v", paths)
	}

	// Regression: DetectFrontend & DetectInputSource work against temp fixtures via Platform interface
	tmp := t.TempDir()
	sqApp := filepath.Join(tmp, "Squirrel.app")
	_ = os.MkdirAll(filepath.Join(sqApp, "Contents"), 0o755)
	_ = os.WriteFile(filepath.Join(sqApp, "Contents", "Info.plist"), []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>CFBundleVersion</key><string>1.1.2</string></dict></plist>`), 0o644)

	hitoolbox := filepath.Join(tmp, "hitoolbox.json")
	_ = os.WriteFile(hitoolbox, []byte(`{"AppleSelectedInputSources":[{"Bundle ID":"im.rime.inputmethod.Squirrel"}]}`), 0o644)

	testPaths := rime.Paths{
		HomeDir:        tmp,
		RimeDir:        filepath.Join(tmp, "Rime"),
		AppDir:         filepath.Join(tmp, "AppDir"),
		SquirrelApp:    sqApp,
		HIToolboxPlist: hitoolbox,
	}

	fe := p.DetectFrontend(context.Background(), testPaths)
	if !fe.Installed || fe.Version != "1.1.2" {
		t.Errorf("DetectFrontend = %+v, want Installed=true Version=1.1.2", fe)
	}
	is := p.DetectInputSource(context.Background(), testPaths)
	if !is.Checked || !is.Enabled {
		t.Errorf("DetectInputSource = %+v, want Checked=true Enabled=true", is)
	}
}
