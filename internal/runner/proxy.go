package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// ProxyMode controls how external network commands (brew, git) route traffic.
type ProxyMode string

const (
	ProxyModeSystem ProxyMode = "system" // Default: auto-read macOS System Proxy (scutil --proxy)
	ProxyModeManual ProxyMode = "manual" // User-specified proxy URL
	ProxyModeDirect ProxyMode = "direct" // Explicitly clear proxy env vars
)

// NetworkConfig is persisted in APP_DIR/network.json (never in RIME_DIR).
type NetworkConfig struct {
	Mode      ProxyMode `json:"mode"`
	ManualURL string    `json:"manual_url,omitempty"`
}

// SystemProxyInfo represents proxy settings parsed from macOS `scutil --proxy`.
type SystemProxyInfo struct {
	HTTPProxy  string
	HTTPSProxy string
	SOCKSProxy string
	Exceptions []string
}

// Summary returns a concise, redacted human-readable description of the detected system proxy.
func (s SystemProxyInfo) Summary() string {
	var parts []string
	if s.HTTPSProxy != "" {
		parts = append(parts, RedactProxyURL(s.HTTPSProxy))
	} else if s.HTTPProxy != "" {
		parts = append(parts, RedactProxyURL(s.HTTPProxy))
	}
	if s.SOCKSProxy != "" && len(parts) == 0 {
		parts = append(parts, RedactProxyURL(s.SOCKSProxy))
	}
	if len(parts) == 0 {
		return "未开启系统代理（直连）"
	}
	return strings.Join(parts, " / ")
}

const defaultNoProxy = "localhost,127.0.0.1,::1,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,.local"

var (
	activeNetMu  sync.RWMutex
	activeNetCfg = NetworkConfig{Mode: ProxyModeSystem}
)

// SetActiveNetworkConfig updates the in-memory proxy configuration used by brew/git runners.
func SetActiveNetworkConfig(cfg NetworkConfig) {
	if cfg.Mode != ProxyModeSystem && cfg.Mode != ProxyModeManual && cfg.Mode != ProxyModeDirect {
		cfg.Mode = ProxyModeSystem
	}
	activeNetMu.Lock()
	activeNetCfg = cfg
	activeNetMu.Unlock()
}

// ActiveNetworkConfig returns the currently active proxy configuration.
func ActiveNetworkConfig() NetworkConfig {
	activeNetMu.RLock()
	cfg := activeNetCfg
	activeNetMu.RUnlock()
	if cfg.Mode == "" {
		cfg.Mode = ProxyModeSystem
	}
	return cfg
}

// LoadNetworkConfig reads APP_DIR/network.json, defaulting to ProxyModeSystem.
func LoadNetworkConfig(appDir string) NetworkConfig {
	cfg := NetworkConfig{Mode: ProxyModeSystem}
	if strings.TrimSpace(appDir) == "" {
		return cfg
	}
	data, err := os.ReadFile(filepath.Join(appDir, "network.json"))
	if err != nil {
		return cfg
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return NetworkConfig{Mode: ProxyModeSystem}
	}
	if cfg.Mode != ProxyModeSystem && cfg.Mode != ProxyModeManual && cfg.Mode != ProxyModeDirect {
		cfg.Mode = ProxyModeSystem
	}
	return cfg
}

// SaveNetworkConfig validates and atomically writes APP_DIR/network.json.
func SaveNetworkConfig(appDir string, cfg NetworkConfig) error {
	if cfg.Mode != ProxyModeSystem && cfg.Mode != ProxyModeManual && cfg.Mode != ProxyModeDirect {
		cfg.Mode = ProxyModeSystem
	}
	if cfg.Mode == ProxyModeManual {
		norm, err := ValidateProxyURL(cfg.ManualURL)
		if err != nil {
			return err
		}
		cfg.ManualURL = norm
	}
	if strings.TrimSpace(appDir) != "" {
		if err := os.MkdirAll(appDir, 0o755); err != nil {
			return err
		}
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return err
		}
		dst := filepath.Join(appDir, "network.json")
		tmp := dst + ".tmp"
		if err := os.WriteFile(tmp, data, 0o600); err != nil {
			return err
		}
		if err := os.Rename(tmp, dst); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	SetActiveNetworkConfig(cfg)
	return nil
}

// ValidateProxyURL validates that raw is an allowed proxy URL (http/https/socks5/socks5h with host).
func ValidateProxyURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("代理地址不能为空，例如 http://127.0.0.1:7890")
	}
	if strings.ContainsAny(s, "\r\n\t ") {
		return "", errors.New("代理地址不能包含空格或换行符")
	}
	// Convenience: if user typed "127.0.0.1:7890" without scheme, default to http://
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("无效的代理地址: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return "", fmt.Errorf("不支持的代理协议 %q（仅支持 http / https / socks5 / socks5h）", u.Scheme)
	}
	if u.Hostname() == "" {
		return "", errors.New("代理地址缺少主机名或 IP")
	}
	return u.String(), nil
}

// RedactProxyURL masks any embedded username/password in a proxy URL before logging or display.
func RedactProxyURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.User == nil {
		return s
	}
	return u.Redacted()
}

// DetectSystemProxy reads the current macOS System Proxy via `/usr/sbin/scutil --proxy`.
func DetectSystemProxy(ctx context.Context) SystemProxyInfo {
	if runtime.GOOS != "darwin" {
		return SystemProxyInfo{}
	}
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(cctx, "/usr/sbin/scutil", "--proxy").Output()
	if err != nil {
		return SystemProxyInfo{}
	}
	return ParseScutilProxy(string(out))
}

// ParseScutilProxy parses the text output of macOS `scutil --proxy`.
func ParseScutilProxy(output string) SystemProxyInfo {
	kv := map[string]string{}
	var exceptions []string
	inExceptions := false

	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "ExceptionsList") && strings.Contains(line, "{") {
			inExceptions = true
			continue
		}
		if inExceptions {
			if line == "}" {
				inExceptions = false
				continue
			}
			if _, val, ok := strings.Cut(line, ":"); ok {
				v := strings.TrimSpace(val)
				if v != "" {
					exceptions = append(exceptions, v)
				}
			}
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			kv[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}

	var info SystemProxyInfo
	info.Exceptions = exceptions
	if kv["HTTPEnable"] == "1" && kv["HTTPProxy"] != "" {
		info.HTTPProxy = formatHostPort("http", kv["HTTPProxy"], kv["HTTPPort"])
	}
	if kv["HTTPSEnable"] == "1" && kv["HTTPSProxy"] != "" {
		info.HTTPSProxy = formatHostPort("http", kv["HTTPSProxy"], kv["HTTPSPort"])
	}
	if kv["SOCKSEnable"] == "1" && kv["SOCKSProxy"] != "" {
		info.SOCKSProxy = formatHostPort("socks5h", kv["SOCKSProxy"], kv["SOCKSPort"])
	}
	return info
}

func formatHostPort(scheme, host, port string) string {
	host = strings.TrimSpace(host)
	port = strings.TrimSpace(port)
	if port != "" && port != "0" {
		return fmt.Sprintf("%s://%s:%s", scheme, host, port)
	}
	return fmt.Sprintf("%s://%s", scheme, host)
}

var proxyEnvKeys = map[string]bool{
	"http_proxy":  true,
	"https_proxy": true,
	"all_proxy":   true,
	"no_proxy":    true,
	"HTTP_PROXY":  true,
	"HTTPS_PROXY": true,
	"ALL_PROXY":   true,
	"NO_PROXY":    true,
}

// BuildExternalNetworkEnv returns a clean environment slice (starting from os.Environ() with stale
// proxy vars removed) applying the active proxy mode + extraEnv for external commands (brew / git).
func BuildExternalNetworkEnv(ctx context.Context, extraEnv []string) (env []string, proxySummary string) {
	return buildExternalNetworkEnvForConfig(ctx, os.Environ(), ActiveNetworkConfig(), extraEnv)
}

func buildExternalNetworkEnvForConfig(ctx context.Context, baseEnv []string, cfg NetworkConfig, extraEnv []string) (env []string, proxySummary string) {
	// Strip any inherited proxy vars first so Direct/System/Manual modes are deterministic.
	cleaned := make([]string, 0, len(baseEnv)+len(extraEnv)+8)
	for _, kv := range baseEnv {
		if k, _, ok := strings.Cut(kv, "="); ok && proxyEnvKeys[k] {
			continue
		}
		cleaned = append(cleaned, kv)
	}

	var httpP, httpsP, allP string
	var extraExceptions []string

	switch cfg.Mode {
	case ProxyModeDirect:
		proxySummary = "直连（不使用代理）"
	case ProxyModeManual:
		if norm, err := ValidateProxyURL(cfg.ManualURL); err == nil {
			httpP, httpsP, allP = norm, norm, norm
			proxySummary = "手动代理：" + RedactProxyURL(norm)
		} else {
			proxySummary = "手动代理无效，已回退直连"
		}
	default: // ProxyModeSystem
		sys := DetectSystemProxy(ctx)
		httpP = sys.HTTPProxy
		httpsP = sys.HTTPSProxy
		allP = sys.SOCKSProxy
		if httpsP == "" && httpP != "" {
			httpsP = httpP
		}
		if httpP == "" && httpsP != "" {
			httpP = httpsP
		}
		extraExceptions = sys.Exceptions
		proxySummary = "系统代理：" + sys.Summary()
	}

	var proxyPairs []string
	if httpP != "" {
		proxyPairs = append(proxyPairs, "http_proxy="+httpP, "HTTP_PROXY="+httpP)
	}
	if httpsP != "" {
		proxyPairs = append(proxyPairs, "https_proxy="+httpsP, "HTTPS_PROXY="+httpsP)
	}
	if allP != "" {
		proxyPairs = append(proxyPairs, "all_proxy="+allP, "ALL_PROXY="+allP)
	}
	if len(proxyPairs) > 0 {
		noProxy := defaultNoProxy
		for _, ex := range extraExceptions {
			ex = strings.TrimSpace(ex)
			if ex != "" && !strings.Contains(noProxy, ex) {
				noProxy += "," + ex
			}
		}
		proxyPairs = append(proxyPairs, "no_proxy="+noProxy, "NO_PROXY="+noProxy)
	}

	return MergeEnv(cleaned, append(proxyPairs, extraEnv...)), proxySummary
}

// MergeEnv merges extra KEY=VAL entries onto base, replacing any existing entry with the same key.
func MergeEnv(base []string, extra []string) []string {
	if len(extra) == 0 {
		return base
	}
	over := make(map[string]string, len(extra))
	order := make([]string, 0, len(extra))
	for _, kv := range extra {
		if k, _, ok := strings.Cut(kv, "="); ok {
			if _, seen := over[k]; !seen {
				order = append(order, k)
			}
			over[k] = kv
		}
	}
	out := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		if k, _, ok := strings.Cut(kv, "="); ok {
			if _, replaced := over[k]; replaced {
				continue
			}
		}
		out = append(out, kv)
	}
	for _, k := range order {
		out = append(out, over[k])
	}
	return out
}
