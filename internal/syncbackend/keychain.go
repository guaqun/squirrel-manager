package syncbackend

import (
	"fmt"
	"strings"
)

const keychainService = "com.guaqun.squirrelmanager.sync"

const (
	accountS3AccessKey = "s3_access_key"
	accountS3SecretKey = "s3_secret_key"
	accountWebDAVUser  = "webdav_username"
	accountWebDAVPass  = "webdav_password"
)

// SaveCredentials stores non-empty sync credentials via native OS credential store
// (macOS Security.framework SecItemAdd/SecItemUpdate — never via CLI argv or plaintext files).
func SaveCredentials(creds Credentials) error {
	pairs := [][2]string{
		{accountS3AccessKey, strings.TrimSpace(creds.S3AccessKey)},
		{accountS3SecretKey, strings.TrimSpace(creds.S3SecretKey)},
		{accountWebDAVUser, strings.TrimSpace(creds.WebDAVUser)},
		{accountWebDAVPass, creds.WebDAVPass},
	}
	for _, p := range pairs {
		if p[1] == "" {
			continue
		}
		if err := keychainSet(p[0], p[1]); err != nil {
			return fmt.Errorf("写入系统钥匙串失败（%s）: %w", p[0], err)
		}
	}
	return nil
}

// LoadCredentials reads stored sync credentials from the native OS credential store.
func LoadCredentials() Credentials {
	return Credentials{
		S3AccessKey: keychainGet(accountS3AccessKey),
		S3SecretKey: keychainGet(accountS3SecretKey),
		WebDAVUser:  keychainGet(accountWebDAVUser),
		WebDAVPass:  keychainGet(accountWebDAVPass),
	}
}
