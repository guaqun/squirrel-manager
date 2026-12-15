package syncbackend

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"squirrel-manager/internal/rime"
)

// BackendType identifies which sync transport is active.
type BackendType string

const (
	BackendLocal  BackendType = "local"
	BackendS3     BackendType = "s3"
	BackendWebDAV BackendType = "webdav"
)

// Config persists ONLY non-secret sync backend configuration in APP_DIR/sync-backend.json.
// Secrets (S3 keys, WebDAV password) are stored exclusively in macOS Keychain.
type Config struct {
	Type BackendType `json:"type"`

	// S3 non-secret settings (compatible with R2 / OSS / COS / MinIO / AWS S3)
	S3Endpoint string `json:"s3_endpoint,omitempty"`
	S3Region   string `json:"s3_region,omitempty"`
	S3Bucket   string `json:"s3_bucket,omitempty"`
	S3Prefix   string `json:"s3_prefix,omitempty"`
	S3UseSSL   bool   `json:"s3_use_ssl"`

	// WebDAV non-secret settings
	WebDAVURL    string `json:"webdav_url,omitempty"`
	WebDAVPrefix string `json:"webdav_prefix,omitempty"`
}

// Credentials holds secret sync credentials in memory only (backed by macOS Keychain).
type Credentials struct {
	S3AccessKey string
	S3SecretKey string
	WebDAVUser  string
	WebDAVPass  string
}

// DefaultConfig returns the default local-directory sync config.
func DefaultConfig() Config {
	return Config{
		Type:         BackendLocal,
		S3UseSSL:     true,
		S3Prefix:     "rime-sync",
		WebDAVPrefix: "rime-sync",
	}
}

// ConfigPath returns APP_DIR/sync-backend.json.
func ConfigPath(appDir string) string {
	return filepath.Join(appDir, "sync-backend.json")
}

// Legacy installations keep their existing sync_dir until settings are saved again.
func legacyStagingDir(appDir string) string {
	return filepath.Join(appDir, "sync-staging")
}

// RemoteStagingDir isolates both Rime's merge input and the adjacent hash cache.
// Hash only the destination and account identity, never the password or secret key.
func RemoteStagingDir(appDir string, cfg Config, creds Credentials) string {
	var fields []string
	if cfg.Type == BackendS3 {
		fields = []string{
			string(cfg.Type), strings.TrimRight(strings.TrimSpace(cfg.S3Endpoint), "/"),
			fmt.Sprint(cfg.S3UseSSL), strings.TrimSpace(cfg.S3Bucket),
			strings.Trim(strings.TrimSpace(cfg.S3Prefix), "/"), strings.TrimSpace(creds.S3AccessKey),
		}
	} else {
		fields = []string{
			string(cfg.Type), strings.TrimRight(strings.TrimSpace(cfg.WebDAVURL), "/"),
			strings.Trim(strings.TrimSpace(cfg.WebDAVPrefix), "/"), strings.TrimSpace(creds.WebDAVUser),
		}
	}
	key, _ := json.Marshal(fields)
	return filepath.Join(appDir, "sync-targets", fmt.Sprintf("%x", sha256.Sum256(key)), "staging")
}

// LoadConfig reads APP_DIR/sync-backend.json, returning DefaultConfig if absent.
func LoadConfig(appDir string) Config {
	cfg, err := readConfig(appDir)
	if err != nil {
		return DefaultConfig()
	}
	return cfg
}

// A missing config is normal for local sync. A damaged config must not silently
// switch a scheduled remote sync to local mode.
func readConfig(appDir string) (Config, error) {
	data, err := os.ReadFile(ConfigPath(appDir))
	if os.IsNotExist(err) {
		return DefaultConfig(), nil
	}
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, err
	}
	if cfg.Type == "" {
		cfg.Type = BackendLocal
	}
	return cfg, nil
}

// SaveConfig writes non-secret sync backend config atomically to APP_DIR/sync-backend.json.
func SaveConfig(appDir string, cfg Config) error {
	if cfg.Type == "" {
		cfg.Type = BackendLocal
	}
	cfg.S3Endpoint = strings.TrimSpace(cfg.S3Endpoint)
	cfg.S3Region = strings.TrimSpace(cfg.S3Region)
	cfg.S3Bucket = strings.TrimSpace(cfg.S3Bucket)
	cfg.S3Prefix = strings.Trim(strings.TrimSpace(cfg.S3Prefix), "/")
	cfg.WebDAVURL = strings.TrimRight(strings.TrimSpace(cfg.WebDAVURL), "/")
	cfg.WebDAVPrefix = strings.Trim(strings.TrimSpace(cfg.WebDAVPrefix), "/")

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return rime.AtomicWriteFile(ConfigPath(appDir), data, 0o644)
}
