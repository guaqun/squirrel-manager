package syncbackend

import (
	"encoding/json"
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

// StagingDir returns APP_DIR/sync-staging, used as Rime's sync_dir when S3 or WebDAV is active.
func StagingDir(appDir string) string {
	return filepath.Join(appDir, "sync-staging")
}

// StatePath returns APP_DIR/sync-state.json for ETag/hash incremental diff tracking.
func StatePath(appDir string) string {
	return filepath.Join(appDir, "sync-state.json")
}

// LoadConfig reads APP_DIR/sync-backend.json, returning DefaultConfig if absent.
func LoadConfig(appDir string) Config {
	def := DefaultConfig()
	data, err := os.ReadFile(ConfigPath(appDir))
	if err != nil {
		return def
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return def
	}
	if cfg.Type == "" {
		cfg.Type = BackendLocal
	}
	return cfg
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
