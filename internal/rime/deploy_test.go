package rime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDeployThreeStates(t *testing.T) {
	tmp := t.TempDir()
	rimeDir := filepath.Join(tmp, "Rime")
	logDir := filepath.Join(tmp, "logs")
	buildFile := filepath.Join(rimeDir, "build", "default.yaml")
	writeFixtureFile(t, buildFile, "schema_list: [a]\n")
	writeFixtureFile(t, filepath.Join(logDir, "rime.Squirrel.INFO"), "line 1\nerror in "+tmp+"/Rime/default.custom.yaml\n")

	paths := Paths{
		HomeDir: tmp,
		RimeDir: rimeDir,
		LogDir:  logDir,
	}

	// 1. Success: reload updates build/default.yaml
	res1 := Deploy(context.Background(), paths, DeployOptions{
		PollInterval: 10 * time.Millisecond,
		PollTimeout:  500 * time.Millisecond,
		ReloadFunc: func(_ context.Context) error {
			go func() {
				time.Sleep(30 * time.Millisecond)
				_ = os.WriteFile(buildFile, []byte("schema_list: [b]\n"), 0o644)
			}()
			return nil
		},
	}, nil)
	if res1.Outcome != DeploySuccess {
		t.Errorf("expected DeploySuccess, got %+v", res1)
	}

	// 2. NoChange: reload returns 0 but build/ never changes
	res2 := Deploy(context.Background(), paths, DeployOptions{
		PollInterval: 10 * time.Millisecond,
		PollTimeout:  80 * time.Millisecond,
		ReloadFunc:   func(_ context.Context) error { return nil },
	}, nil)
	if res2.Outcome != DeployNoChange {
		t.Errorf("expected DeployNoChange, got %+v", res2)
	}
	if !strings.Contains(res2.LogTail, "~/Rime/default.custom.yaml") {
		t.Errorf("expected redacted home path in LogTail, got %q", res2.LogTail)
	}

	// 3. Failed: reload returns error
	res3 := Deploy(context.Background(), paths, DeployOptions{
		PollInterval: 10 * time.Millisecond,
		PollTimeout:  80 * time.Millisecond,
		ReloadFunc:   func(_ context.Context) error { return errors.New("exit status 1") },
	}, nil)
	if res3.Outcome != DeployFailed {
		t.Errorf("expected DeployFailed, got %+v", res3)
	}

	// 4. Canceled
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(25 * time.Millisecond)
		cancel()
	}()
	res4 := Deploy(ctx, paths, DeployOptions{
		PollInterval: 10 * time.Millisecond,
		PollTimeout:  2 * time.Second,
		ReloadFunc:   func(_ context.Context) error { return nil },
	}, nil)
	if res4.Outcome != DeployCanceled {
		t.Errorf("expected DeployCanceled, got %+v", res4)
	}
}

func TestDeployBinChangeAndNewErrorLogDetection(t *testing.T) {
	tmp := t.TempDir()
	rimeDir := filepath.Join(tmp, "Rime")
	logDir := filepath.Join(tmp, "logs")
	binFile := filepath.Join(rimeDir, "build", "rime_ice.table.bin")
	errLog := filepath.Join(logDir, "rime.Squirrel.ERROR")

	writeFixtureFile(t, binFile, "old-bin")
	writeFixtureFile(t, errLog, "E20261214 10:00:00 old historical error should be ignored\n")

	paths := Paths{HomeDir: tmp, RimeDir: rimeDir, LogDir: logDir}

	// 1. Only .bin changes (e.g. custom phrase rebuild) -> DeploySuccess (historical error ignored!)
	resBin := Deploy(context.Background(), paths, DeployOptions{
		PollInterval: 10 * time.Millisecond,
		PollTimeout:  500 * time.Millisecond,
		WasPending:   true,
		ReloadFunc: func(_ context.Context) error {
			go func() {
				time.Sleep(25 * time.Millisecond)
				_ = os.WriteFile(binFile, []byte("new-bin-content"), 0o644)
			}()
			return nil
		},
	}, nil)
	if resBin.Outcome != DeploySuccess {
		t.Errorf("expected DeploySuccess on .bin change, got %+v", resBin)
	}

	// 2. Newly appended ERROR line during deploy -> DeployFailed even if reload returned 0
	resErr := Deploy(context.Background(), paths, DeployOptions{
		PollInterval: 10 * time.Millisecond,
		PollTimeout:  500 * time.Millisecond,
		WasPending:   true,
		ReloadFunc: func(_ context.Context) error {
			go func() {
				time.Sleep(20 * time.Millisecond)
				f, _ := os.OpenFile(errLog, os.O_APPEND|os.O_WRONLY, 0o644)
				if f != nil {
					_, _ = f.WriteString("E20261214 22:00:00 yaml syntax error in " + tmp + "/Rime/default.custom.yaml\n")
					_ = f.Close()
				}
			}()
			return nil
		},
	}, nil)
	if resErr.Outcome != DeployFailed {
		t.Errorf("expected DeployFailed when new ERROR log is emitted, got %+v", resErr)
	}
	if !strings.Contains(resErr.LogTail, "~/Rime/default.custom.yaml") {
		t.Errorf("expected redacted home path in error LogTail, got %q", resErr.LogTail)
	}

	// 3. NoChange when WasPending=false gives accurate non-misleading detail
	resClean := Deploy(context.Background(), paths, DeployOptions{
		PollInterval: 10 * time.Millisecond,
		PollTimeout:  60 * time.Millisecond,
		WasPending:   false,
		ReloadFunc:   func(_ context.Context) error { return nil },
	}, nil)
	if resClean.Outcome != DeployNoChange || !strings.Contains(resClean.Detail, "无待部署") {
		t.Errorf("expected accurate NoChange detail when WasPending=false, got %+v", resClean)
	}
}

func TestDeployAdvancesViaUserLastBuildTime(t *testing.T) {
	tmp := t.TempDir()
	rimeDir := filepath.Join(tmp, "Rime")
	userYAML := filepath.Join(rimeDir, "user.yaml")
	writeFixtureFile(t, userYAML, "var:\n  last_build_time: 1700000000\n")

	res := Deploy(context.Background(), Paths{HomeDir: tmp, RimeDir: rimeDir}, DeployOptions{
		PollInterval: 10 * time.Millisecond,
		PollTimeout:  400 * time.Millisecond,
		WasPending:   false,
		ReloadFunc: func(_ context.Context) error {
			go func() {
				time.Sleep(25 * time.Millisecond)
				_ = os.WriteFile(userYAML, []byte("var:\n  last_build_time: 1700000999\n"), 0o644)
			}()
			return nil
		},
	}, nil)
	if res.Outcome != DeploySuccess || !strings.Contains(res.Message, "已确认部署状态") {
		t.Errorf("expected DeploySuccess via last_build_time advance, got %+v", res)
	}
}
