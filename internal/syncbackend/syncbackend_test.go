package syncbackend

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"squirrel-manager/internal/rime"
)

func TestDetectLocalCloudDirs(t *testing.T) {
	home := t.TempDir()
	_ = os.MkdirAll(filepath.Join(home, "Library", "Mobile Documents", "com~apple~CloudDocs"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, "Nutstore Files"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, "Library", "CloudStorage", "OneDrive-Personal"), 0o755)
	_ = os.MkdirAll(filepath.Join(home, "Syncthing"), 0o755)

	dirs := DetectLocalCloudDirs(home)
	if len(dirs) != 4 {
		t.Fatalf("len(DetectLocalCloudDirs) = %d, want 4 (%+v)", len(dirs), dirs)
	}
	found := map[string]bool{}
	for _, d := range dirs {
		found[d.Provider] = true
		if !strings.HasSuffix(d.SuggestedPath, "RimeSync") {
			t.Errorf("expected SuggestedPath to end with RimeSync, got %q", d.SuggestedPath)
		}
	}
	for _, want := range []string{"iCloud Drive", "坚果云", "OneDrive", "Syncthing"} {
		if !found[want] {
			t.Errorf("missing expected provider %q", want)
		}
	}
}

func TestSaveLoadConfigContainsNoSecrets(t *testing.T) {
	appDir := t.TempDir()
	cfg := Config{
		Type:         BackendS3,
		S3Endpoint:   "xxx.r2.cloudflarestorage.com",
		S3Region:     "auto",
		S3Bucket:     "my-rime-bucket",
		S3Prefix:     "rime-sync",
		S3UseSSL:     true,
		WebDAVURL:    "https://dav.example.com/dav",
		WebDAVPrefix: "rime-sync",
	}
	if err := SaveConfig(appDir, cfg); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}
	raw, _ := os.ReadFile(ConfigPath(appDir))
	lower := strings.ToLower(string(raw))
	for _, forbidden := range []string{"secret", "password", "access_key", "token"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("sync-backend.json must never contain secret field %q:\n%s", forbidden, string(raw))
		}
	}
	loaded := LoadConfig(appDir)
	if loaded.Type != BackendS3 || loaded.S3Bucket != "my-rime-bucket" {
		t.Errorf("LoadConfig mismatch: %+v", loaded)
	}
}

func TestNewS3ClientValidation(t *testing.T) {
	if _, err := NewS3Client(Config{Type: BackendS3}, Credentials{}); err == nil {
		t.Errorf("expected error for missing S3 endpoint")
	}
	c, err := NewS3Client(Config{
		Type:       BackendS3,
		S3Endpoint: "play.min.io",
		S3Bucket:   "test-bucket",
		S3Prefix:   "rime",
		S3UseSSL:   true,
	}, Credentials{
		S3AccessKey: "ak",
		S3SecretKey: "sk",
	})
	if err != nil || c == nil {
		t.Fatalf("NewS3Client valid config failed: %v", err)
	}
	if got := c.objectKey("mac-1/rime_ice.userdb.txt"); got != "rime/mac-1/rime_ice.userdb.txt" {
		t.Errorf("objectKey = %q", got)
	}
}

type handlerTransport struct {
	h http.Handler
}

func (ht handlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rec := httptest.NewRecorder()
	ht.h.ServeHTTP(rec, req)
	return rec.Result(), nil
}

// In-memory mock WebDAV handler supporting PROPFIND (Depth 0/1), MKCOL, GET, PUT + Basic Auth.
func newMockWebDAVTransport(t *testing.T, wantUser, wantPass string) (http.RoundTripper, *sync.Mutex, map[string][]byte) {
	t.Helper()
	var mu sync.Mutex
	files := map[string][]byte{}
	dirs := map[string]bool{"/": true, "/dav": true}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != wantUser || p != wantPass {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		cleanPath := strings.TrimRight(r.URL.Path, "/")
		if cleanPath == "" {
			cleanPath = "/"
		}
		mu.Lock()
		defer mu.Unlock()

		switch r.Method {
		case "MKCOL":
			dirs[cleanPath] = true
			w.WriteHeader(http.StatusCreated)
		case "PUT":
			data, _ := io.ReadAll(r.Body)
			files[cleanPath] = data
			// Ensure parent dirs exist
			parts := strings.Split(strings.Trim(cleanPath, "/"), "/")
			cur := ""
			for i := 0; i < len(parts)-1; i++ {
				cur += "/" + parts[i]
				dirs[cur] = true
			}
			w.WriteHeader(http.StatusCreated)
		case "GET":
			data, exists := files[cleanPath]
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data)
		case "PROPFIND":
			depth := r.Header.Get("Depth")
			if !dirs[cleanPath] {
				if _, exists := files[cleanPath]; !exists {
					w.WriteHeader(http.StatusNotFound)
					return
				}
			}
			var sb strings.Builder
			sb.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:">`)
			sb.WriteString(fmt.Sprintf(`<D:response><D:href>%s/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop></D:propstat></D:response>`, cleanPath))
			if depth == "1" {
				// Auto-derive parent directories for any seeded remote files
				for f := range files {
					parts := strings.Split(strings.Trim(f, "/"), "/")
					cur := ""
					for i := 0; i < len(parts)-1; i++ {
						cur += "/" + parts[i]
						dirs[cur] = true
					}
				}
				prefix := cleanPath + "/"
				// Direct child directories
				for d := range dirs {
					if strings.HasPrefix(d, prefix) {
						rest := strings.TrimPrefix(d, prefix)
						if rest != "" && !strings.Contains(rest, "/") {
							sb.WriteString(fmt.Sprintf(`<D:response><D:href>%s/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop></D:propstat></D:response>`, d))
						}
					}
				}
				// Direct child files
				for f, data := range files {
					if strings.HasPrefix(f, prefix) {
						rest := strings.TrimPrefix(f, prefix)
						if rest != "" && !strings.Contains(rest, "/") {
							sum := sha256.Sum256(data)
							etag := hex.EncodeToString(sum[:8])
							sb.WriteString(fmt.Sprintf(`<D:response><D:href>%s</D:href><D:propstat><D:prop><D:getcontentlength>%d</D:getcontentlength><D:getetag>"%s"</D:getetag><D:getlastmodified>%s</D:getlastmodified></D:prop></D:propstat></D:response>`,
								f, len(data), etag, time.Now().UTC().Format(http.TimeFormat)))
						}
					}
				}
			}
			sb.WriteString(`</D:multistatus>`)
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(sb.String()))
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	return handlerTransport{h: handler}, &mu, files
}

func TestWebDAVBidirectionalMultiDeviceSync(t *testing.T) {
	rt, mu, remoteFiles := newMockWebDAVTransport(t, "alice", "secret-pass")

	// Seed remote with Device B's sync file
	mu.Lock()
	remoteFiles["/dav/rime-sync/mac-B/rime_ice.userdb.txt"] = []byte("# from device B\n你好\tni hao\t5\n")
	mu.Unlock()

	tmp := t.TempDir()
	paths := rime.Paths{
		HomeDir: tmp,
		RimeDir: filepath.Join(tmp, "Rime"),
		AppDir:  filepath.Join(tmp, "AppDir"),
	}
	cfg := Config{
		Type:         BackendWebDAV,
		WebDAVURL:    "http://mock.dav.local/dav",
		WebDAVPrefix: "rime-sync",
	}
	creds := Credentials{WebDAVUser: "alice", WebDAVPass: "secret-pass"}

	client, err := NewWebDAVClient(cfg, creds)
	if err != nil {
		t.Fatal(err)
	}
	client.http = &http.Client{Transport: rt}

	// Simulate Squirrel --sync merging mac-B and writing mac-A output into stagingDir/mac-A/
	localSyncHook := func(_ context.Context, stagingDir string) rime.SyncResult {
		// Verify mac-B's file was pulled BEFORE local Squirrel --sync runs!
		bFile := filepath.Join(stagingDir, "mac-B", "rime_ice.userdb.txt")
		if _, err := os.Stat(bFile); err != nil {
			return rime.SyncResult{Outcome: rime.SyncFailed, Detail: "mac-B file not pulled before local sync"}
		}
		aDir := filepath.Join(stagingDir, "mac-A")
		_ = os.MkdirAll(aDir, 0o755)
		_ = os.WriteFile(filepath.Join(aDir, "rime_ice.userdb.txt"), []byte("# merged from A+B\n"), 0o644)
		return rime.SyncResult{Outcome: rime.SyncSuccess, Message: "ok"}
	}

	staging := RemoteStagingDir(paths.AppDir, cfg, creds)
	// 1st sync: pulls mac-B (1), pushes mac-A (1)
	res1, err := runRemoteSync(context.Background(), staging, client, "mac-A", localSyncHook, nil)
	if err != nil {
		t.Fatalf("1st RunRemoteSync failed: %v", err)
	}
	if res1.Pulled != 1 || res1.Pushed != 1 {
		t.Errorf("1st sync = %+v, want Pulled=1 Pushed=1", res1)
	}

	// Verify remote now has mac-A's uploaded file
	mu.Lock()
	uploadedA := string(remoteFiles["/dav/rime-sync/mac-A/rime_ice.userdb.txt"])
	mu.Unlock()
	if uploadedA != "# merged from A+B\n" {
		t.Errorf("remote mac-A file = %q, want # merged from A+B", uploadedA)
	}

	// 2nd sync with no changes: must skip both pull and push!
	res2, err := runRemoteSync(context.Background(), staging, client, "mac-A", localSyncHook, nil)
	if err != nil {
		t.Fatalf("2nd RunRemoteSync failed: %v", err)
	}
	if res2.Pulled != 0 || res2.Pushed != 0 || res2.Skipped < 2 {
		t.Errorf("2nd sync should skip unchanged files, got %+v", res2)
	}

	// A cached local hash must not hide a missing remote object.
	mu.Lock()
	delete(remoteFiles, "/dav/rime-sync/mac-A/rime_ice.userdb.txt")
	mu.Unlock()
	repaired, err := runRemoteSync(context.Background(), staging, client, "mac-A", localSyncHook, nil)
	if err != nil || repaired.Pushed != 1 {
		t.Fatalf("missing object not re-uploaded: %+v err=%v", repaired, err)
	}

	// Wrong credentials: fails cleanly at Step 1 and leaves local staging intact!
	badClient, _ := NewWebDAVClient(cfg, Credentials{WebDAVUser: "alice", WebDAVPass: "wrong"})
	badClient.http = &http.Client{Transport: rt}
	if _, err := runRemoteSync(context.Background(), staging, badClient, "mac-A", localSyncHook, nil); err == nil {
		t.Errorf("expected auth error with wrong WebDAV password")
	}
	gotLocalB, err := os.ReadFile(filepath.Join(staging, "mac-B", "rime_ice.userdb.txt"))
	if err != nil || !strings.Contains(string(gotLocalB), "from device B") {
		t.Errorf("failed sync should not corrupt local staging dir")
	}
}

func TestScheduleConfigAndPlistGeneration(t *testing.T) {
	tmp := t.TempDir()
	def := LoadScheduleConfig(tmp)
	if def.Enabled || def.Mode != ScheduleDaily || def.Hour != 21 || def.Minute != 30 {
		t.Fatalf("unexpected default schedule: %+v", def)
	}

	daily := ScheduleConfig{Enabled: true, Mode: ScheduleDaily, Hour: 21, Minute: 30}
	if err := SaveScheduleConfig(tmp, daily); err != nil {
		t.Fatalf("SaveScheduleConfig: %v", err)
	}
	loaded := LoadScheduleConfig(tmp)
	if !loaded.Enabled || loaded.Hour != 21 || loaded.Minute != 30 {
		t.Fatalf("loaded = %+v", loaded)
	}

	plistDaily := BuildLaunchAgentPlist("/Applications/鼠管家.app/Contents/MacOS/鼠管家", tmp, daily)
	for _, want := range []string{
		LaunchAgentLabel,
		"<string>--sync-now</string>",
		"<key>StartCalendarInterval</key>",
		"<integer>21</integer>",
		"<integer>30</integer>",
		"<false/>",
	} {
		if !strings.Contains(plistDaily, want) {
			t.Errorf("daily plist missing %q:\n%s", want, plistDaily)
		}
	}

	interval := ScheduleConfig{Enabled: true, Mode: ScheduleInterval, IntervalHours: 4}
	plistInt := BuildLaunchAgentPlist("/Applications/鼠管家.app/Contents/MacOS/鼠管家", tmp, interval)
	if !strings.Contains(plistInt, "<key>StartInterval</key>") || !strings.Contains(plistInt, "<integer>14400</integer>") {
		t.Errorf("interval plist missing StartInterval 14400:\n%s", plistInt)
	}
}

func TestHeadlessSyncUsesSavedSettingsAndLock(t *testing.T) {
	tmp := t.TempDir()
	p := rime.Paths{HomeDir: tmp, AppDir: filepath.Join(tmp, "app"), RimeDir: filepath.Join(tmp, "copy"), LogDir: filepath.Join(tmp, "logs")}
	if err := RunHeadlessSync(context.Background(), p); err == nil || LoadAutoSyncStatus(p.AppDir).Success {
		t.Fatal("empty settings accepted")
	}
	if _, err := rime.SaveSyncSettings(filepath.Join(p.RimeDir, "installation.yaml"), nil, filepath.Join(tmp, "sync"), "mac-A"); err != nil {
		t.Fatal(err)
	}
	session, err := BeginSync(p)
	if err != nil {
		t.Fatal(err)
	}
	err = RunHeadlessSync(context.Background(), p)
	session.Close()
	if err == nil {
		t.Fatal("overlapping sync accepted")
	}
	if err := RunHeadlessSync(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	// A fixture directory must reach RunSync's test-mode guard, never a real Squirrel.
	if got := LoadAutoSyncStatus(p.AppDir); got.Outcome != rime.SyncNoChange || !strings.Contains(got.Message, "测试目录") {
		t.Fatalf("unexpected status %+v", got)
	}
}

func TestRemoteSessionIsolatesTargets(t *testing.T) {
	p := rime.Paths{HomeDir: t.TempDir(), AppDir: t.TempDir(), RimeDir: t.TempDir(), LogDir: t.TempDir()}
	session, err := BeginSync(p)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	cfg := Config{Type: BackendS3, S3Endpoint: "example.invalid", S3Bucket: "one", S3Prefix: "sync"}
	creds := Credentials{S3AccessKey: "account-A"}
	dir1 := RemoteStagingDir(p.AppDir, cfg, creds)
	if dir1 == RemoteStagingDir(p.AppDir, cfg, Credentials{S3AccessKey: "account-B"}) {
		t.Fatal("accounts share state")
	}
	cfg.S3Bucket = "two"
	dir2 := RemoteStagingDir(p.AppDir, cfg, creds)
	if dir1 == dir2 {
		t.Fatal("buckets share state")
	}
	// Exercise the full merge pipeline with two independent in-memory WebDAV servers.
	dav := Config{Type: BackendWebDAV, WebDAVURL: "http://mock.dav.local/dav"}
	account := Credentials{WebDAVUser: "user", WebDAVPass: "pass"}
	dir1 = RemoteStagingDir(p.AppDir, dav, account)
	dav.WebDAVURL = "http://another.dav.local/dav"
	dir2 = RemoteStagingDir(p.AppDir, dav, account)
	if dir1 == dir2 {
		t.Fatal("servers share state")
	}
	for _, dir := range []string{dir1, dir2} {
		rt, _, files := newMockWebDAVTransport(t, "user", "pass")
		if dir == dir1 {
			dav.WebDAVURL = "http://mock.dav.local/dav"
		} else {
			dav.WebDAVURL = "http://another.dav.local/dav"
		}
		client, err := NewWebDAVClient(dav, account)
		if err != nil {
			t.Fatal(err)
		}
		client.http = &http.Client{Transport: rt}
		if dir == dir1 {
			files["/dav/mac-B/default.custom.yaml"] = []byte("patch: {}")
		}
		opts := rime.SyncOptions{SyncDir: dir, InstallationID: "mac-A", PollTimeout: 200 * time.Millisecond, SyncFunc: func(context.Context) error {
			_, err := os.Stat(filepath.Join(dir, "mac-B", "default.custom.yaml"))
			if dir == dir1 && err != nil {
				t.Fatalf("first target missing device: %v", err)
			}
			if dir == dir2 && !os.IsNotExist(err) {
				t.Fatal("stale device from target one")
			}
			device := filepath.Join(dir, "mac-A")
			if err := os.MkdirAll(device, 0o755); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(device, "dict.txt"), []byte("data"), 0o644)
		}}
		entry := HistoryEntry{}
		res := session.runRemote(context.Background(), opts, client, &entry, nil, nil)
		if entry.Pushed != 1 || len(entry.Files) != entry.Pulled+entry.Pushed || entry.Files[len(entry.Files)-1] != "↑ dict.txt" {
			t.Fatalf("incomplete transfer history: %+v", entry)
		}
		if res.Outcome != rime.SyncSuccess || string(files["/dav/mac-A/dict.txt"]) != "data" {
			t.Fatalf("sync result=%+v files=%v", res, files)
		}
	}
}

func TestHeadlessSyncRejectsDamagedConfig(t *testing.T) {
	p := rime.Paths{HomeDir: t.TempDir(), AppDir: t.TempDir(), RimeDir: t.TempDir()}
	if _, err := rime.SaveSyncSettings(filepath.Join(p.RimeDir, "installation.yaml"), nil, t.TempDir(), "mac-A"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ConfigPath(p.AppDir), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RunHeadlessSync(context.Background(), p); err == nil {
		t.Fatal("invalid backend silently used local mode")
	}
	if st := LoadAutoSyncStatus(p.AppDir); st.Success || st.Outcome != rime.SyncFailed {
		t.Fatalf("wrong failure status: %+v", st)
	}
}
