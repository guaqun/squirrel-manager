package syncbackend

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
)

// WebDAVClient implements RemoteClient using standard HTTP PROPFIND / MKCOL / GET / PUT.
type WebDAVClient struct {
	baseURL string
	prefix  string
	user    string
	pass    string
	http    *http.Client
}

// NewWebDAVClient creates a native Go net/http WebDAV client.
func NewWebDAVClient(cfg Config, creds Credentials) (*WebDAVClient, error) {
	rawURL := strings.TrimRight(strings.TrimSpace(cfg.WebDAVURL), "/")
	if rawURL == "" {
		return nil, errors.New("WebDAV 地址不能为空")
	}
	parsedBase, err := url.ParseRequestURI(rawURL)
	if err != nil {
		return nil, fmt.Errorf("无效的 WebDAV 地址: %w", err)
	}
	baseHost := parsedBase.Host
	client := &http.Client{
		Timeout: 30 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("WebDAV 重定向次数过多")
			}
			// Preserve BasicAuth on same-host redirects (e.g. /dir -> /dir/)
			if req.URL.Host == baseHost && len(via) > 0 {
				if auth := via[0].Header.Get("Authorization"); auth != "" {
					req.Header.Set("Authorization", auth)
				}
			}
			return nil
		},
	}
	return &WebDAVClient{
		baseURL: rawURL,
		prefix:  strings.Trim(strings.TrimSpace(cfg.WebDAVPrefix), "/"),
		user:    strings.TrimSpace(creds.WebDAVUser),
		pass:    creds.WebDAVPass,
		http:    client,
	}, nil
}

func (w *WebDAVClient) fullURL(relPath string) string {
	u := w.baseURL
	if w.prefix != "" {
		u += "/" + encodePathSegments(w.prefix)
	}
	rel := strings.Trim(relPath, "/")
	if rel != "" {
		u += "/" + encodePathSegments(rel)
	}
	return u
}

func encodePathSegments(p string) string {
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		parts[i] = url.PathEscape(seg)
	}
	return strings.Join(parts, "/")
}

func (w *WebDAVClient) doRequest(ctx context.Context, method, targetURL string, body io.Reader, headers map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, targetURL, body)
	if err != nil {
		return nil, err
	}
	if w.user != "" || w.pass != "" {
		req.SetBasicAuth(w.user, w.pass)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return w.http.Do(req)
}

func (w *WebDAVClient) TestConnection(ctx context.Context) error {
	// Ensure prefix collection exists or check base URL via PROPFIND Depth: 0
	resp, err := w.doRequest(ctx, "PROPFIND", w.baseURL+"/", nil, map[string]string{
		"Depth": "0",
	})
	if err != nil {
		return fmt.Errorf("连接 WebDAV 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("WebDAV 认证失败（HTTP %d），请检查用户名和密码", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("WebDAV 返回异常状态码 HTTP %d", resp.StatusCode)
	}
	if w.prefix != "" {
		if err := w.ensureDir(ctx, ""); err != nil {
			return err
		}
	}
	return nil
}

func (w *WebDAVClient) ensureDir(ctx context.Context, relDir string) error {
	fullRel := w.prefix
	if relDir != "" && relDir != "." {
		if fullRel != "" {
			fullRel += "/" + strings.Trim(relDir, "/")
		} else {
			fullRel = strings.Trim(relDir, "/")
		}
	}
	if fullRel == "" {
		return nil
	}
	parts := strings.Split(fullRel, "/")
	cur := w.baseURL
	built := ""
	for _, seg := range parts {
		if seg == "" {
			continue
		}
		if built != "" {
			built += "/" + seg
		} else {
			built = seg
		}
		cur += "/" + url.PathEscape(seg)

		// 1. Check if directory already exists via PROPFIND Depth: 0 (RFC 4918 returns 207 Multi-Status)
		dirNotFound := false
		chkResp, chkErr := w.doRequest(ctx, "PROPFIND", cur+"/", nil, map[string]string{"Depth": "0"})
		if chkErr == nil {
			_ = chkResp.Body.Close()
			if chkResp.StatusCode == http.StatusMultiStatus {
				continue
			}
			if chkResp.StatusCode == http.StatusNotFound {
				dirNotFound = true
			}
		}

		// 2. Try MKCOL without trailing slash first (RFC 4918), fallback to with trailing slash
		resp, err := w.doRequest(ctx, "MKCOL", cur, nil, nil)
		if err != nil {
			return fmt.Errorf("创建远端目录 %s 失败: %w", built, err)
		}
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusMovedPermanently || resp.StatusCode == http.StatusFound ||
			resp.StatusCode == http.StatusTemporaryRedirect || resp.StatusCode == http.StatusPermanentRedirect ||
			resp.StatusCode == http.StatusBadRequest {
			resp2, err2 := w.doRequest(ctx, "MKCOL", cur+"/", nil, nil)
			if err2 != nil {
				return fmt.Errorf("创建远端目录 %s 失败: %w", built, err2)
			}
			bodyBytes, _ = io.ReadAll(io.LimitReader(resp2.Body, 256))
			_ = resp2.Body.Close()
			resp = resp2
		}

		// 201 Created / 200 OK / 204 No Content mean created; 405 only means "already exists" if PROPFIND didn't say 404.
		if resp.StatusCode == http.StatusCreated || resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusNoContent {
			continue
		}
		if resp.StatusCode == http.StatusMethodNotAllowed && !dirNotFound {
			continue
		}
		detail := strings.TrimSpace(string(bodyBytes))
		if detail != "" {
			return fmt.Errorf("WebDAV 自动创建目录 %s 失败（HTTP %d: %s）", built, resp.StatusCode, detail)
		}
		return fmt.Errorf("WebDAV 自动创建目录 %s 失败（HTTP %d，请确认该账号有写入权限，且 WebDAV 地址/前缀指向可写的共享目录而非只读根目录）", built, resp.StatusCode)
	}
	return nil
}

func (w *WebDAVClient) List(ctx context.Context) ([]RemoteObject, error) {
	// First list prefix directory (Depth: 1) to find device subdirectories, then list each subdirectory (Depth: 1).
	// Using Depth: 1 twice works even on WebDAV servers (like Nutstore/Nextcloud) that disable Depth: infinity.
	rootEntries, err := w.propfindDepth1(ctx, "")
	if err != nil {
		return nil, err
	}
	var out []RemoteObject
	for _, entry := range rootEntries {
		if !entry.isDir {
			out = append(out, entry.obj)
			continue
		}
		subEntries, serr := w.propfindDepth1(ctx, entry.obj.RelPath)
		if serr != nil {
			return nil, fmt.Errorf("列举 WebDAV 设备目录 %s 失败: %w", entry.obj.RelPath, serr)
		}
		for _, se := range subEntries {
			if !se.isDir {
				out = append(out, se.obj)
			}
		}
	}
	return out, nil
}

type davEntry struct {
	isDir bool
	obj   RemoteObject
}

func (w *WebDAVClient) propfindDepth1(ctx context.Context, relDir string) ([]davEntry, error) {
	target := w.fullURL(relDir)
	if !strings.HasSuffix(target, "/") {
		target += "/"
	}
	resp, err := w.doRequest(ctx, "PROPFIND", target, nil, map[string]string{
		"Depth": "1",
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("PROPFIND %s 返回 HTTP %d", relDir, resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	uBase, _ := url.Parse(w.fullURL(""))
	prefixPath := strings.TrimRight(uBase.Path, "/")
	reqURL, _ := url.Parse(target)
	selfPath := strings.TrimRight(reqURL.Path, "/")

	return parseWebDAVMultistatus(body, prefixPath, selfPath)
}

func parseWebDAVMultistatus(xmlBytes []byte, prefixPath, selfPath string) ([]davEntry, error) {
	type resourceType struct {
		Collection *struct{} `xml:"collection"`
	}
	type prop struct {
		GetContentLength string       `xml:"getcontentlength"`
		GetETag          string       `xml:"getetag"`
		GetLastModified  string       `xml:"getlastmodified"`
		ResourceType     resourceType `xml:"resourcetype"`
	}
	type propstat struct {
		Prop prop `xml:"prop"`
	}
	type response struct {
		Href     string     `xml:"href"`
		Propstat []propstat `xml:"propstat"`
	}
	type multistatus struct {
		Responses []response `xml:"response"`
	}

	var ms multistatus
	if err := xml.Unmarshal(xmlBytes, &ms); err != nil {
		return nil, fmt.Errorf("解析 WebDAV XML 响应失败: %w", err)
	}

	var out []davEntry
	for _, r := range ms.Responses {
		href := strings.TrimSpace(r.Href)
		if u, err := url.Parse(href); err == nil && u.Path != "" {
			href = u.Path
		}
		unescaped, err := url.PathUnescape(href)
		if err == nil {
			href = unescaped
		}
		cleanHref := strings.TrimRight(href, "/")
		if cleanHref == selfPath || cleanHref == prefixPath {
			continue
		}
		rel := strings.TrimPrefix(cleanHref, prefixPath+"/")
		rel = strings.Trim(rel, "/")
		if rel == "" || rel == cleanHref && prefixPath != "" {
			continue
		}

		isDir := strings.HasSuffix(r.Href, "/")
		var size int64
		var etag string
		var modTime time.Time
		for _, ps := range r.Propstat {
			if ps.Prop.ResourceType.Collection != nil {
				isDir = true
			}
			if ps.Prop.GetContentLength != "" {
				if n, perr := strconv.ParseInt(strings.TrimSpace(ps.Prop.GetContentLength), 10, 64); perr == nil {
					size = n
				}
			}
			if ps.Prop.GetETag != "" {
				etag = strings.Trim(strings.TrimSpace(ps.Prop.GetETag), `"`)
			}
			if ps.Prop.GetLastModified != "" {
				if t, terr := http.ParseTime(strings.TrimSpace(ps.Prop.GetLastModified)); terr == nil {
					modTime = t
				}
			}
		}
		out = append(out, davEntry{
			isDir: isDir,
			obj: RemoteObject{
				RelPath:      rel,
				Size:         size,
				ETag:         etag,
				LastModified: modTime,
			},
		})
	}
	return out, nil
}

func (w *WebDAVClient) Download(ctx context.Context, relPath string) ([]byte, error) {
	resp, err := w.doRequest(ctx, "GET", w.fullURL(relPath), nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("下载 %s 失败（HTTP %d）", relPath, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func (w *WebDAVClient) Upload(ctx context.Context, relPath string, data []byte) error {
	dir := path.Dir(strings.Trim(relPath, "/"))
	if err := w.ensureDir(ctx, dir); err != nil {
		return err
	}
	resp, err := w.doRequest(ctx, "PUT", w.fullURL(relPath), bytes.NewReader(data), map[string]string{
		"Content-Type": "application/octet-stream",
	})
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		detail := strings.TrimSpace(string(bodyBytes))
		if detail != "" {
			return fmt.Errorf("上传 %s 失败（HTTP %d: %s）", relPath, resp.StatusCode, detail)
		}
		return fmt.Errorf("上传 %s 失败（HTTP %d）", relPath, resp.StatusCode)
	}
	return nil
}
