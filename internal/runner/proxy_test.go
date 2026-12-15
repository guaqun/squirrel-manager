package runner

import (
	"context"
	"strings"
	"testing"
)

func TestParseScutilProxy(t *testing.T) {
	sample := `<dictionary> {
  ExceptionsList : <array> {
    0 : 127.0.0.1
    1 : *.local
    2 : 192.168.0.0/16
  }
  HTTPEnable : 1
  HTTPPort : 7890
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7890
  HTTPSProxy : 127.0.0.1
  SOCKSEnable : 1
  SOCKSPort : 7891
  SOCKSProxy : 127.0.0.1
}`
	got := ParseScutilProxy(sample)
	if got.HTTPProxy != "http://127.0.0.1:7890" {
		t.Errorf("HTTPProxy = %q, want http://127.0.0.1:7890", got.HTTPProxy)
	}
	if got.HTTPSProxy != "http://127.0.0.1:7890" {
		t.Errorf("HTTPSProxy = %q, want http://127.0.0.1:7890", got.HTTPSProxy)
	}
	if got.SOCKSProxy != "socks5h://127.0.0.1:7891" {
		t.Errorf("SOCKSProxy = %q, want socks5h://127.0.0.1:7891", got.SOCKSProxy)
	}
	if len(got.Exceptions) != 3 {
		t.Errorf("Exceptions = %v, want 3 entries", got.Exceptions)
	}

	disabled := ParseScutilProxy("<dictionary> {\n  HTTPEnable : 0\n  HTTPSEnable : 0\n  SOCKSEnable : 0\n}")
	if disabled.HTTPProxy != "" || disabled.HTTPSProxy != "" || disabled.SOCKSProxy != "" {
		t.Errorf("expected empty proxy when disabled, got %+v", disabled)
	}
}

func TestValidateAndRedactProxyURL(t *testing.T) {
	if got, err := ValidateProxyURL("127.0.0.1:7890"); err != nil || got != "http://127.0.0.1:7890" {
		t.Errorf("bare host:port = (%q, %v)", got, err)
	}
	if got, err := ValidateProxyURL("socks5://127.0.0.1:1080"); err != nil || got != "socks5://127.0.0.1:1080" {
		t.Errorf("socks5 = (%q, %v)", got, err)
	}
	if _, err := ValidateProxyURL("ftp://127.0.0.1:21"); err == nil {
		t.Errorf("expected ftp scheme to be rejected")
	}
	if _, err := ValidateProxyURL("http://127.0.0.1:7890 bad"); err == nil {
		t.Errorf("expected whitespace to be rejected")
	}

	redacted := RedactProxyURL("http://alice:secret123@127.0.0.1:7890")
	if strings.Contains(redacted, "secret123") {
		t.Errorf("password leaked in redacted URL: %q", redacted)
	}
	if RedactProxyURL("http://127.0.0.1:7890") != "http://127.0.0.1:7890" {
		t.Errorf("plain URL should stay unchanged")
	}
}

func TestNetworkConfigPersistenceAndEnvIsolation(t *testing.T) {
	tmp := t.TempDir()
	// Default is system
	if cfg := LoadNetworkConfig(tmp); cfg.Mode != ProxyModeSystem {
		t.Fatalf("default mode = %q, want system", cfg.Mode)
	}

	// Save manual
	if err := SaveNetworkConfig(tmp, NetworkConfig{Mode: ProxyModeManual, ManualURL: "127.0.0.1:7890"}); err != nil {
		t.Fatalf("SaveNetworkConfig manual: %v", err)
	}
	loaded := LoadNetworkConfig(tmp)
	if loaded.Mode != ProxyModeManual || loaded.ManualURL != "http://127.0.0.1:7890" {
		t.Fatalf("loaded = %+v", loaded)
	}

	// Manual mode injects proxy + LAN NO_PROXY
	base := []string{"PATH=/usr/bin", "HTTP_PROXY=http://stale:9999"}
	env, _ := buildExternalNetworkEnvForConfig(context.Background(), base, loaded, []string{"HOMEBREW_NO_AUTO_UPDATE=1"})
	envMap := map[string]string{}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	if envMap["HTTPS_PROXY"] != "http://127.0.0.1:7890" {
		t.Errorf("HTTPS_PROXY = %q", envMap["HTTPS_PROXY"])
	}
	if !strings.Contains(envMap["NO_PROXY"], "192.168.0.0/16") {
		t.Errorf("NO_PROXY missing LAN range: %q", envMap["NO_PROXY"])
	}
	if envMap["HOMEBREW_NO_AUTO_UPDATE"] != "1" {
		t.Errorf("extraEnv missing")
	}

	// Direct mode strips inherited proxy vars
	directEnv, _ := buildExternalNetworkEnvForConfig(context.Background(), base, NetworkConfig{Mode: ProxyModeDirect}, nil)
	for _, kv := range directEnv {
		if strings.HasPrefix(strings.ToUpper(kv), "HTTP_PROXY=") || strings.HasPrefix(strings.ToUpper(kv), "HTTPS_PROXY=") {
			t.Errorf("direct mode leaked proxy var: %s", kv)
		}
	}
}
