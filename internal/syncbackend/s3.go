package syncbackend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// S3Client implements RemoteClient over S3-compatible storage (Cloudflare R2, Aliyun OSS, Tencent COS, MinIO, AWS S3).
type S3Client struct {
	client *minio.Client
	bucket string
	prefix string
}

// NewS3Client initializes a native minio-go S3 client from non-secret Config and Keychain Credentials.
func NewS3Client(cfg Config, creds Credentials) (*S3Client, error) {
	endpoint := strings.TrimSpace(cfg.S3Endpoint)
	endpoint = strings.TrimPrefix(endpoint, "https://")
	endpoint = strings.TrimPrefix(endpoint, "http://")
	endpoint = strings.TrimRight(endpoint, "/")
	if endpoint == "" {
		return nil, errors.New("S3 Endpoint 不能为空")
	}
	bucket := strings.TrimSpace(cfg.S3Bucket)
	if bucket == "" {
		return nil, errors.New("S3 Bucket 不能为空")
	}
	if strings.TrimSpace(creds.S3AccessKey) == "" || strings.TrimSpace(creds.S3SecretKey) == "" {
		return nil, errors.New("请填写 S3 Access Key 与 Secret Key（将安全存入 macOS 钥匙串）")
	}

	mc, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(strings.TrimSpace(creds.S3AccessKey), strings.TrimSpace(creds.S3SecretKey), ""),
		Secure: cfg.S3UseSSL,
		Region: strings.TrimSpace(cfg.S3Region),
	})
	if err != nil {
		return nil, fmt.Errorf("初始化 S3 客户端失败: %w", err)
	}
	return &S3Client{
		client: mc,
		bucket: bucket,
		prefix: strings.Trim(strings.TrimSpace(cfg.S3Prefix), "/"),
	}, nil
}

func (s *S3Client) objectKey(relPath string) string {
	rel := strings.TrimPrefix(relPath, "/")
	if s.prefix == "" {
		return rel
	}
	return s.prefix + "/" + rel
}

func (s *S3Client) stripPrefix(key string) string {
	if s.prefix == "" {
		return strings.TrimPrefix(key, "/")
	}
	return strings.TrimPrefix(key, s.prefix+"/")
}

func (s *S3Client) TestConnection(ctx context.Context) error {
	exists, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return fmt.Errorf("连接 S3 失败: %w", err)
	}
	if !exists {
		return fmt.Errorf("存储桶 %q 不存在或无权访问", s.bucket)
	}
	return nil
}

func (s *S3Client) List(ctx context.Context) ([]RemoteObject, error) {
	listPrefix := s.prefix
	if listPrefix != "" {
		listPrefix += "/"
	}
	var out []RemoteObject
	for obj := range s.client.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{
		Prefix:    listPrefix,
		Recursive: true,
	}) {
		if obj.Err != nil {
			return nil, obj.Err
		}
		if strings.HasSuffix(obj.Key, "/") {
			continue
		}
		rel := s.stripPrefix(obj.Key)
		if rel == "" {
			continue
		}
		out = append(out, RemoteObject{
			RelPath:      rel,
			Size:         obj.Size,
			ETag:         strings.Trim(obj.ETag, `"`),
			LastModified: obj.LastModified,
		})
	}
	return out, nil
}

func (s *S3Client) Download(ctx context.Context, relPath string) ([]byte, error) {
	obj, err := s.client.GetObject(ctx, s.bucket, s.objectKey(relPath), minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	defer obj.Close()
	return io.ReadAll(obj)
}

func (s *S3Client) Upload(ctx context.Context, relPath string, data []byte) error {
	_, err := s.client.PutObject(
		ctx,
		s.bucket,
		s.objectKey(relPath),
		bytes.NewReader(data),
		int64(len(data)),
		minio.PutObjectOptions{ContentType: "application/octet-stream"},
	)
	return err
}
