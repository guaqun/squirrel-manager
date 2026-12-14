package doctor

import (
	"testing"
	"time"

	"squirrel-manager/internal/rime"
)

func TestEvaluateHealthyAndOnboarding(t *testing.T) {
	basePaths := rime.Paths{
		HomeDir:     "/Users/demo",
		RimeDir:     "/Users/demo/Library/Rime",
		SquirrelApp: "/Library/Input Methods/Squirrel.app",
	}

	// 1. Fresh machine: Squirrel & rime-ice missing -> ShowOnboarding = true, step 4 = false
	empty := rime.EnvironmentSnapshot{Paths: basePaths}
	rep := Evaluate(empty)
	if !rep.ShowOnboarding {
		t.Errorf("expected ShowOnboarding=true on empty env")
	}
	if rep.Onboarding[3].Done {
		t.Errorf("expected step 4 Done=false when prior steps are incomplete")
	}
	if rep.ErrorCount < 2 {
		t.Errorf("expected at least 2 errors on empty env, got %d", rep.ErrorCount)
	}

	// 2. Squirrel + rime-ice installed, deployed, but InputSource NOT enabled -> ShowOnboarding=true, step 4=false
	noInput := rime.EnvironmentSnapshot{
		Paths:         basePaths,
		Squirrel:      rime.SquirrelStatus{Installed: true, Version: "1.1.2"},
		InputSource:   rime.InputSourceStatus{Checked: true, Enabled: false},
		RimeDirExists: true,
		RimeIce:       rime.RimeIceStatus{Installed: true},
		Deploy:        rime.DeployCheckStatus{State: rime.DeployStateDeployed, BuildExists: true},
	}
	repNoInput := Evaluate(noInput)
	if !repNoInput.ShowOnboarding {
		t.Errorf("expected ShowOnboarding=true when InputSource is not enabled")
	}
	if repNoInput.Onboarding[3].Done {
		t.Errorf("expected step 4 Done=false when step 2 (InputSource) is not done")
	}

	// 3. Healthy setup with verified rime-ice git install
	healthy := rime.EnvironmentSnapshot{
		Paths: basePaths,
		Squirrel: rime.SquirrelStatus{
			Installed:    true,
			Version:      "1.1.2",
			UpdateStatus: rime.UpdateUpToDate,
		},
		InputSource: rime.InputSourceStatus{
			Checked:    true,
			Enabled:    true,
			MatchedIDs: []string{"im.rime.inputmethod.Squirrel"},
		},
		RimeDirExists:     true,
		HasGit:            true,
		CurrentSchemaID:   "rime_ice",
		CurrentSchemaName: "雾凇拼音",
		RimeIce: rime.RimeIceStatus{
			Installed:    true,
			GitInstalled: true,
			GitCommit:    "abc1234",
			GitDate:      "2026-12-01",
		},
		CustomYAMLs: []rime.CustomYAMLStatus{
			{FileName: "default.custom.yaml", Valid: true},
		},
		Deploy: rime.DeployCheckStatus{
			State:           rime.DeployStateDeployed,
			BuildExists:     true,
			LatestBuildTime: time.Now(),
		},
		Sync: rime.SyncStatus{
			Configured:     true,
			SyncDir:        "/Users/demo/RimeSync",
			InstallationID: "demo-mac",
			HasSynced:      true,
			LastSyncTime:   time.Now(),
		},
		Phrases: rime.PhraseStats{
			FileName: "custom_phrase.txt",
			Exists:   true,
			Count:    12,
		},
	}

	rep2 := Evaluate(healthy)
	if rep2.ShowOnboarding {
		t.Errorf("expected ShowOnboarding=false on healthy env")
	}
	if !rep2.Onboarding[3].Done {
		t.Errorf("expected step 4 Done=true when all steps complete")
	}
	if rep2.ErrorCount != 0 || rep2.WarnCount != 0 {
		t.Errorf("expected 0 errors & 0 warnings, got %d errors, %d warnings", rep2.ErrorCount, rep2.WarnCount)
	}
	if rep2.GitNotice == "" {
		t.Errorf("expected GitNotice to be populated when RimeIce.GitInstalled=true")
	}
}
