package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"squirrel-manager/internal/catalog"
	"squirrel-manager/internal/doctor"
	"squirrel-manager/internal/rime"
	"squirrel-manager/internal/runner"
	"squirrel-manager/internal/snapshot"
	"squirrel-manager/internal/syncbackend"
)

const (
	PageOverview   = "overview"
	PageSchemas    = "schemas"
	PageInput      = "input"
	PagePhrases    = "phrases"
	PageAppearance = "appearance"
	PageAppRules   = "app_rules"
	PageBackup     = "backup"
	PageSettings   = "settings"
)

const updateCacheTTL = 24 * time.Hour

// LogEntry records an activity or command execution event in the log drawer.
type LogEntry struct {
	ID      int
	Time    string
	Command string
	Output  string
	Failed  bool
}

// State holds all reactive UI state for Squirrel Manager.
type State struct {
	Win        *mygo.Window
	Paths      rime.Paths
	AppIconImg ui.ImageSource

	// Navigation & appearance
	Page      *ui.Signal[string]
	ThemeMode *ui.Signal[int] // 0=System, 1=Light, 2=Dark

	// Detection & doctor state
	Loading             *ui.Signal[bool]
	Loaded              *ui.Signal[bool]
	UpdateChecking      *ui.Signal[bool]
	Snapshot            *ui.Signal[rime.EnvironmentSnapshot]
	Report              *ui.Signal[doctor.Report]
	OnboardingDismissed *ui.Signal[bool]

	// Long-running operation status & cancellation (install, upgrade, rime-ice, sync)
	BusyMessage *ui.Signal[string]
	busyCancel  context.CancelFunc

	// Pending deploy & 3-state deploy verification
	PendingDeploy       *ui.Signal[bool]
	Deploying           *ui.Signal[bool]
	DeployStage         *ui.Signal[string]
	DeployResult        *ui.Signal[rime.DeployResult]
	HasDeployResult     *ui.Signal[bool]
	deployResultGen     uint64
	RollbackCandidateID *ui.Signal[string]
	deployCancel        context.CancelFunc

	// Refresh concurrency control (main thread only)
	refreshGen    uint64
	refreshCancel context.CancelFunc

	// 24h in-memory cache for explicit Squirrel brew update check (main thread only)
	updateCheckedAt     time.Time
	cachedSquirrelVer   string
	cachedUpdateStatus  rime.UpdateCheckStatus
	cachedLatestVersion string

	// External modification conflict dialog
	ConfirmOverwrite      *ui.Signal[bool]
	ConflictFile          *ui.Signal[string]
	pendingConflictReload func()
	pendingConflictForce  func()

	// Input Settings page (M1)
	InputCfg *ui.Signal[rime.InputSettings]

	// Phrases page (M1)
	PhraseDoc           *ui.Signal[*rime.PhraseDoc]
	PhraseEntries       *ui.Signal[[]rime.PhraseEntry]
	PhraseQuery         *ui.Signal[string]
	PhraseFormWord      *ui.Signal[string]
	PhraseFormCode      *ui.Signal[string]
	PhraseFormWeight    *ui.Signal[string]
	PhraseEditingLine   *ui.Signal[int]
	PhraseHighlightLine *ui.Signal[int]
	ConfirmDeletePhrase *ui.Signal[bool]
	PendingDeletePhrase *ui.Signal[rime.PhraseEntry]
	BatchImportOpen     *ui.Signal[bool]
	BatchBuf            *editor.Buffer
	BatchEditorState    *editor.State

	// Appearance & Per-App Rules page (M1 + v0.1.1 Theme Personalization)
	AppearanceCfg            *ui.Signal[rime.AppearanceSettings]
	AppearanceDirty          *ui.Signal[bool]
	AppearanceTab            *ui.Signal[int] // 0=主题画廊, 1=自定义配色, 2=排版细项, 3=按应用规则
	PreviewDark              *ui.Signal[bool]
	DraftBaseTheme           *ui.Signal[string]
	DraftLightPalette        *ui.Signal[rime.ThemePalette]
	DraftDarkPalette         *ui.Signal[rime.ThemePalette]
	DraftFontFace            *ui.Signal[string]
	DraftFontPoint           *ui.Signal[int]
	DraftLabelFontPoint      *ui.Signal[int]
	DraftCommentFontPoint    *ui.Signal[int]
	DraftCornerRadius        *ui.Signal[int]
	DraftHilitedCornerRadius *ui.Signal[int]
	DraftBorderHeight        *ui.Signal[int]
	DraftBorderWidth         *ui.Signal[int]
	DraftSpacing             *ui.Signal[int]
	DraftLineSpacing         *ui.Signal[int]
	DraftShadowSize          *ui.Signal[int]
	DraftTranslucency        *ui.Signal[bool]
	DraftLayout              *ui.Signal[string]
	DraftInlinePreedit       *ui.Signal[bool]
	ColorBackInput           *ui.Signal[string]
	ColorBackAlpha           *ui.Signal[int] // 50..100
	ColorBorderInput         *ui.Signal[string]
	ColorCandTextInput       *ui.Signal[string]
	ColorHiliteBackInput     *ui.Signal[string]
	ColorHiliteTextInput     *ui.Signal[string]
	ColorLabelInput          *ui.Signal[string]
	ColorCommentInput        *ui.Signal[string]
	WallpaperExtracting      *ui.Signal[bool]
	NewAppBundleID           *ui.Signal[string]
	NewAppMode               *ui.Signal[int]
	AppIconsVer              *ui.Signal[int]

	// M2: Rime-ice updater & schema management
	RimeIceCheck      *ui.Signal[catalog.UpdateCheckResult]
	RimeIceChecking   *ui.Signal[bool]
	PendingUpdatePlan *ui.Signal[*catalog.UpdatePlan]
	ConfirmUpdatePlan *ui.Signal[bool]
	LastUpdateReport  *ui.Signal[catalog.UpdateReport]
	HasUpdateReport   *ui.Signal[bool]
	updateReportGen   uint64

	// M2: Squirrel install / upgrade dialogs
	ConfirmSquirrelInstall *ui.Signal[bool]
	ConfirmSquirrelUpgrade *ui.Signal[bool]

	// M2: Snapshots & Rollback
	Snapshots              *ui.Signal[[]snapshot.Info]
	SnapshotKeepCount      *ui.Signal[int]
	ConfirmFullSnapshot    *ui.Signal[bool]
	ConfirmRestoreSnapshot *ui.Signal[bool]
	PendingRestoreSnap     *ui.Signal[snapshot.Info]
	RestoreIncludeUserDB   *ui.Signal[bool]
	ConfirmDeleteSnapshot  *ui.Signal[bool]
	PendingDeleteSnap      *ui.Signal[snapshot.Info]
	SnapshotDetailOpen     *ui.Signal[bool]
	ViewingSnapshot        *ui.Signal[snapshot.Info]

	// M2+: Sync configuration, 3-mode backend (Local / S3 / WebDAV), cloud dir suggestions
	SyncDirInput       *ui.Signal[string]
	SyncIDInput        *ui.Signal[string]
	SyncDirty          *ui.Signal[bool]
	SyncAdvancedOpen   *ui.Signal[bool]
	SyncCardHighlight  *ui.Signal[bool]
	SyncStepStatus     *ui.Signal[string]
	SyncResult         *ui.Signal[rime.SyncResult]
	HasSyncResult      *ui.Signal[bool]
	syncResultGen      uint64
	SyncBackendMode    *ui.Signal[int] // 0=Local, 1=S3, 2=WebDAV
	DetectedCloudDirs  *ui.Signal[[]syncbackend.DetectedCloudDir]
	TestingConnection  *ui.Signal[bool]
	S3Endpoint         *ui.Signal[string]
	S3Region           *ui.Signal[string]
	S3Bucket           *ui.Signal[string]
	S3Prefix           *ui.Signal[string]
	S3UseSSL           *ui.Signal[bool]
	S3AccessKey        *ui.Signal[string]
	S3SecretKey        *ui.Signal[string]
	WebDAVURL          *ui.Signal[string]
	WebDAVPrefix       *ui.Signal[string]
	WebDAVUser         *ui.Signal[string]
	WebDAVPass         *ui.Signal[string]
	syncBackendLoaded  bool
	OtherSyncDevices      *ui.Signal[[]rime.SyncDeviceBackup]
	ConfirmRestoreSyncDev *ui.Signal[bool]
	PendingRestoreSyncDev *ui.Signal[rime.SyncDeviceBackup]

	// Scheduled auto-sync (macOS launchd, zero resident RAM)
	ScheduleEnabled  *ui.Signal[bool]
	ScheduleMode     *ui.Signal[int] // 0=daily, 1=interval
	ScheduleHour     *ui.Signal[int]
	ScheduleMinute   *ui.Signal[int]
	ScheduleInterval *ui.Signal[int]
	AutoSyncStatus   *ui.Signal[syncbackend.AutoSyncStatus]

	// Network proxy settings (for brew / git)
	ProxyMode           *ui.Signal[int] // 0=system, 1=manual, 2=direct
	ProxyManualURL      *ui.Signal[string]
	DetectedSystemProxy *ui.Signal[string]

	// Log drawer (command logs + Squirrel runtime logs)
	LogOpen            *ui.Signal[bool]
	LogTab             *ui.Signal[int]
	Logs               *ui.Signal[[]LogEntry]
	SquirrelLogTail    *ui.Signal[string]
	SquirrelLogPath    *ui.Signal[string]
	SquirrelLogModTime *ui.Signal[string]
	nextLogID          int

	// Config file mtime watcher
	watchMu       sync.Mutex
	watchedMtimes map[string]int64
}

// NewState initializes the application state using DefaultPaths().
func NewState() *State {
	paths := rime.DefaultPaths()
	batchBuf := editor.NewBuffer("")
	batchEd := &editor.State{
		Buffer: batchBuf,
	}
	defAdj := rime.DefaultThemeAdjustments()
	defTheme := rime.FindBuiltinTheme(rime.BaseThemeCreamOrange)
	backRGB, backAlpha := rime.SplitColorAlpha(defTheme.Light.BackColor)

	netCfg := runner.LoadNetworkConfig(paths.AppDir)
	runner.SetActiveNetworkConfig(netCfg)
	proxyModeIdx := 0
	switch netCfg.Mode {
	case runner.ProxyModeManual:
		proxyModeIdx = 1
	case runner.ProxyModeDirect:
		proxyModeIdx = 2
	}

	schedCfg := syncbackend.LoadScheduleConfig(paths.AppDir)
	schedModeIdx := 0
	if schedCfg.Mode == syncbackend.ScheduleInterval {
		schedModeIdx = 1
	}
	autoSyncSt := syncbackend.LoadAutoSyncStatus(paths.AppDir)

	return &State{
		Paths:                  paths,
		Page:                   ui.NewSignal(PageOverview),
		ThemeMode:              ui.NewSignal(0),
		Loading:                ui.NewSignal(false),
		Loaded:                 ui.NewSignal(false),
		UpdateChecking:         ui.NewSignal(false),
		Snapshot:               ui.NewSignalFunc(rime.EnvironmentSnapshot{Paths: paths}, nil),
		Report:                 ui.NewSignalFunc(doctor.Report{}, nil),
		OnboardingDismissed:    ui.NewSignal(false),
		BusyMessage:            ui.NewSignal(""),
		PendingDeploy:          ui.NewSignal(false),
		Deploying:              ui.NewSignal(false),
		DeployStage:            ui.NewSignal(""),
		DeployResult:           ui.NewSignalFunc(rime.DeployResult{}, nil),
		HasDeployResult:        ui.NewSignal(false),
		RollbackCandidateID:    ui.NewSignal(""),
		ConfirmOverwrite:       ui.NewSignal(false),
		ConflictFile:           ui.NewSignal(""),
		InputCfg:               ui.NewSignalFunc(rime.InputSettings{PageSize: 5}, nil),
		PhraseDoc:              ui.NewSignalFunc[*rime.PhraseDoc](nil, nil),
		PhraseEntries:          ui.NewSignalFunc([]rime.PhraseEntry(nil), nil),
		PhraseQuery:            ui.NewSignal(""),
		PhraseFormWord:         ui.NewSignal(""),
		PhraseFormCode:         ui.NewSignal(""),
		PhraseFormWeight:       ui.NewSignal(""),
		PhraseEditingLine:      ui.NewSignal(-1),
		PhraseHighlightLine:    ui.NewSignal(-1),
		ConfirmDeletePhrase:    ui.NewSignal(false),
		PendingDeletePhrase:    ui.NewSignalFunc(rime.PhraseEntry{}, nil),
		BatchImportOpen:        ui.NewSignal(false),
		BatchBuf:               batchBuf,
		BatchEditorState:       batchEd,
		AppearanceCfg:            ui.NewSignalFunc(rime.AppearanceSettings{BaseThemeID: rime.BaseThemeCreamOrange, LightPalette: defTheme.Light, DarkPalette: defTheme.Dark, Adjustments: defAdj}, nil),
		AppearanceDirty:          ui.NewSignal(false),
		AppearanceTab:            ui.NewSignal(0),
		PreviewDark:              ui.NewSignal(false),
		DraftBaseTheme:           ui.NewSignal(rime.BaseThemeCreamOrange),
		DraftLightPalette:        ui.NewSignalFunc(defTheme.Light, nil),
		DraftDarkPalette:         ui.NewSignalFunc(defTheme.Dark, nil),
		DraftFontFace:            ui.NewSignal(defAdj.FontFace),
		DraftFontPoint:           ui.NewSignal(defAdj.FontPoint),
		DraftLabelFontPoint:      ui.NewSignal(defAdj.LabelFontPoint),
		DraftCommentFontPoint:    ui.NewSignal(defAdj.CommentFontPoint),
		DraftCornerRadius:        ui.NewSignal(defAdj.CornerRadius),
		DraftHilitedCornerRadius: ui.NewSignal(defAdj.HilitedCornerRadius),
		DraftBorderHeight:        ui.NewSignal(defAdj.BorderHeight),
		DraftBorderWidth:         ui.NewSignal(defAdj.BorderWidth),
		DraftSpacing:             ui.NewSignal(defAdj.Spacing),
		DraftLineSpacing:         ui.NewSignal(defAdj.LineSpacing),
		DraftShadowSize:          ui.NewSignal(defAdj.ShadowSize),
		DraftTranslucency:        ui.NewSignal(defAdj.Translucency),
		DraftLayout:              ui.NewSignal(defAdj.CandidateListLayout),
		DraftInlinePreedit:       ui.NewSignal(defAdj.InlinePreedit),
		ColorBackInput:           ui.NewSignal(backRGB),
		ColorBackAlpha:           ui.NewSignal(backAlpha),
		ColorBorderInput:         ui.NewSignal(rime.PreviewHex(defTheme.Light.BorderColor)),
		ColorCandTextInput:       ui.NewSignal(rime.PreviewHex(defTheme.Light.CandidateTextColor)),
		ColorHiliteBackInput:     ui.NewSignal(rime.PreviewHex(defTheme.Light.HilitedCandidateBack)),
		ColorHiliteTextInput:     ui.NewSignal(rime.PreviewHex(defTheme.Light.HilitedCandidateText)),
		ColorLabelInput:          ui.NewSignal(rime.PreviewHex(defTheme.Light.LabelColor)),
		ColorCommentInput:        ui.NewSignal(rime.PreviewHex(defTheme.Light.CommentTextColor)),
		WallpaperExtracting:      ui.NewSignal(false),
		NewAppBundleID:           ui.NewSignal(""),
		NewAppMode:               ui.NewSignal(0),
		AppIconsVer:              ui.NewSignal(0),
		RimeIceCheck:           ui.NewSignalFunc(catalog.UpdateCheckResult{}, nil),
		RimeIceChecking:        ui.NewSignal(false),
		PendingUpdatePlan:      ui.NewSignalFunc[*catalog.UpdatePlan](nil, nil),
		ConfirmUpdatePlan:      ui.NewSignal(false),
		LastUpdateReport:       ui.NewSignalFunc(catalog.UpdateReport{}, nil),
		HasUpdateReport:        ui.NewSignal(false),
		ConfirmSquirrelInstall: ui.NewSignal(false),
		ConfirmSquirrelUpgrade: ui.NewSignal(false),
		Snapshots:              ui.NewSignalFunc([]snapshot.Info(nil), nil),
		SnapshotKeepCount:      ui.NewSignal(10),
		ConfirmFullSnapshot:    ui.NewSignal(false),
		ConfirmRestoreSnapshot: ui.NewSignal(false),
		PendingRestoreSnap:     ui.NewSignalFunc(snapshot.Info{}, nil),
		RestoreIncludeUserDB:   ui.NewSignal(false),
		ConfirmDeleteSnapshot:  ui.NewSignal(false),
		PendingDeleteSnap:      ui.NewSignalFunc(snapshot.Info{}, nil),
		SnapshotDetailOpen:     ui.NewSignal(false),
		ViewingSnapshot:        ui.NewSignalFunc(snapshot.Info{}, nil),
		SyncDirInput:           ui.NewSignal(""),
		SyncIDInput:            ui.NewSignal(""),
		SyncDirty:              ui.NewSignal(false),
		SyncAdvancedOpen:       ui.NewSignal(false),
		SyncCardHighlight:      ui.NewSignal(false),
		SyncStepStatus:         ui.NewSignal(""),
		SyncResult:             ui.NewSignalFunc(rime.SyncResult{}, nil),
		HasSyncResult:          ui.NewSignal(false),
		SyncBackendMode:        ui.NewSignal(0),
		DetectedCloudDirs:      ui.NewSignalFunc([]syncbackend.DetectedCloudDir(nil), nil),
		TestingConnection:      ui.NewSignal(false),
		S3Endpoint:             ui.NewSignal(""),
		S3Region:               ui.NewSignal("auto"),
		S3Bucket:               ui.NewSignal(""),
		S3Prefix:               ui.NewSignal("rime-sync"),
		S3UseSSL:               ui.NewSignal(true),
		S3AccessKey:            ui.NewSignal(""),
		S3SecretKey:            ui.NewSignal(""),
		WebDAVURL:              ui.NewSignal(""),
		WebDAVPrefix:           ui.NewSignal("rime-sync"),
		WebDAVUser:             ui.NewSignal(""),
		WebDAVPass:             ui.NewSignal(""),
		OtherSyncDevices:       ui.NewSignalFunc([]rime.SyncDeviceBackup(nil), nil),
		ConfirmRestoreSyncDev:  ui.NewSignal(false),
		PendingRestoreSyncDev:  ui.NewSignalFunc(rime.SyncDeviceBackup{}, nil),
		ScheduleEnabled:        ui.NewSignal(schedCfg.Enabled),
		ScheduleMode:           ui.NewSignal(schedModeIdx),
		ScheduleHour:           ui.NewSignal(schedCfg.Hour),
		ScheduleMinute:         ui.NewSignal(schedCfg.Minute),
		ScheduleInterval:       ui.NewSignal(schedCfg.IntervalHours),
		AutoSyncStatus:         ui.NewSignalFunc(autoSyncSt, nil),
		ProxyMode:              ui.NewSignal(proxyModeIdx),
		ProxyManualURL:         ui.NewSignal(netCfg.ManualURL),
		DetectedSystemProxy:    ui.NewSignal("检测中…"),
		LogOpen:                ui.NewSignal(false),
		LogTab:                 ui.NewSignal(0),
		Logs:                   ui.NewSignalFunc([]LogEntry(nil), nil),
		SquirrelLogTail:        ui.NewSignal(""),
		SquirrelLogPath:        ui.NewSignal(""),
		SquirrelLogModTime:     ui.NewSignal(""),
		watchedMtimes:          map[string]int64{},
	}
}

func (st *State) AttachWindow(win *mygo.Window) {
	st.Win = win
}

func (st *State) SetAppIcon(pngBytes []byte) {
	if len(pngBytes) == 0 {
		return
	}
	if src, err := ui.DecodeImage(pngBytes); err == nil {
		st.AppIconImg = src
	}
}

func (st *State) ApplyTheme(c *ui.Context, mode int) {
	switch mode {
	case 1:
		c.SetTheme(ui.LightTheme())
	case 2:
		c.SetTheme(ui.DarkTheme())
	default:
		c.SetTheme(nil)
	}
}

func (st *State) IsBusy() bool {
	return st.BusyMessage.Get() != "" || st.Deploying.Get()
}

func (st *State) CancelBusy(c *ui.Context) {
	if st.deployCancel != nil {
		st.deployCancel()
		c.Toast("正在取消重新部署…")
		return
	}
	if st.busyCancel != nil {
		st.busyCancel()
		c.Toast("正在取消当前操作…")
	}
}

func (st *State) appendLog(command, output string, failed bool) {
	st.nextLogID++
	entry := LogEntry{
		ID:      st.nextLogID,
		Time:    time.Now().Format("15:04:05"),
		Command: command,
		Output:  strings.TrimSpace(output),
		Failed:  failed,
	}
	st.Logs.Update(func(prev []LogEntry) []LogEntry {
		out := make([]LogEntry, 0, len(prev)+1)
		out = append(out, entry)
		if len(prev) > 99 {
			prev = prev[:99]
		}
		out = append(out, prev...)
		return out
	})
}

func (st *State) promptConflict(fileName string, onReload, onForce func()) {
	st.ConflictFile.Set(fileName)
	st.pendingConflictReload = onReload
	st.pendingConflictForce = onForce
	st.ConfirmOverwrite.Set(true)
}

func (st *State) HandleConflictReload() {
	fn := st.pendingConflictReload
	st.pendingConflictReload = nil
	st.pendingConflictForce = nil
	if fn != nil {
		fn()
	}
}

func (st *State) HandleConflictForce() {
	fn := st.pendingConflictForce
	st.pendingConflictReload = nil
	st.pendingConflictForce = nil
	if fn != nil {
		fn()
	}
}

// Refresh runs a fast, strictly local, read-only detection pass and reloads all config & snapshot models.
func (st *State) Refresh(c *ui.Context) {
	if st.Loading.Peek() {
		return
	}
	if st.refreshCancel != nil {
		st.refreshCancel()
	}
	st.refreshGen++
	gen := st.refreshGen
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	st.refreshCancel = cancel

	paths := st.Paths
	st.Loading.Set(true)

	go func() {
		defer cancel()
		snap := rime.Detect(ctx, paths)
		inputCfg, _ := rime.ReadInputSettings(paths.RimeDir, snap.CurrentSchemaID, snap.CurrentSchemaName)
		phraseDoc, _ := rime.LoadPhraseDoc(snap.Phrases.FilePath)
		appCfg, _ := rime.ReadAppearanceSettings(paths.RimeDir)
		snaps, _ := snapshot.List(paths)
		cloudDirs := syncbackend.DetectLocalCloudDirs(paths.HomeDir)
		backendCfg := syncbackend.LoadConfig(paths.AppDir)
		var backendCreds syncbackend.Credentials
		needCreds := !st.syncBackendLoaded
		if needCreds {
			backendCreds = syncbackend.LoadCredentials()
		}
		otherDevices := rime.ListOtherSyncDevices(snap.Sync.SyncDir, snap.Sync.InstallationID)
		sqLog, sqLogPath, _ := rime.ReadSquirrelLogTail(paths.LogDir, paths.HomeDir, 80)
		sqLogMod := ""
		if sqLogPath != "" {
			if info, serr := os.Stat(sqLogPath); serr == nil {
				sqLogMod = info.ModTime().Format("2006-01-02 15:04:05")
			}
		}

		c.Post(func() {
			if gen != st.refreshGen {
				return
			}
			if snap.Squirrel.Installed &&
				!st.updateCheckedAt.IsZero() &&
				time.Since(st.updateCheckedAt) < updateCacheTTL &&
				st.cachedSquirrelVer == snap.Squirrel.Version {
				snap.Squirrel.UpdateStatus = st.cachedUpdateStatus
				snap.Squirrel.LatestVersion = st.cachedLatestVersion
			}
			rep := doctor.Evaluate(snap)
			st.Snapshot.Set(snap)
			st.Report.Set(rep)
			st.PendingDeploy.Set(snap.Deploy.State == rime.DeployStatePending)
			st.InputCfg.Set(inputCfg)
			if phraseDoc != nil {
				st.PhraseDoc.Set(phraseDoc)
				st.PhraseEntries.Set(phraseDoc.Entries())
			}
			st.AppearanceCfg.Set(appCfg)
			if !st.AppearanceDirty.Peek() {
				st.applyAppearanceToDraft(appCfg)
			}
			st.Snapshots.Set(snaps)
			st.DetectedCloudDirs.Set(cloudDirs)
			if needCreds {
				st.syncBackendLoaded = true
				switch backendCfg.Type {
				case syncbackend.BackendS3:
					st.SyncBackendMode.Set(1)
				case syncbackend.BackendWebDAV:
					st.SyncBackendMode.Set(2)
				default:
					st.SyncBackendMode.Set(0)
				}
				st.S3Endpoint.Set(backendCfg.S3Endpoint)
				if backendCfg.S3Region != "" {
					st.S3Region.Set(backendCfg.S3Region)
				}
				st.S3Bucket.Set(backendCfg.S3Bucket)
				if backendCfg.S3Prefix != "" {
					st.S3Prefix.Set(backendCfg.S3Prefix)
				}
				st.S3UseSSL.Set(backendCfg.S3UseSSL)
				st.WebDAVURL.Set(backendCfg.WebDAVURL)
				if backendCfg.WebDAVPrefix != "" {
					st.WebDAVPrefix.Set(backendCfg.WebDAVPrefix)
				}
				st.S3AccessKey.Set(backendCreds.S3AccessKey)
				st.S3SecretKey.Set(backendCreds.S3SecretKey)
				st.WebDAVUser.Set(backendCreds.WebDAVUser)
				st.WebDAVPass.Set(backendCreds.WebDAVPass)
			}
			if !st.SyncDirty.Peek() {
				dir := snap.Sync.SyncDir
				if dir == "" && paths.HomeDir != "" {
					dir = filepath.Join(paths.HomeDir, "Documents", "鼠须管备份")
				}
				st.SyncDirInput.Set(dir)
				id := snap.Sync.InstallationID
				if id == "" {
					if host, err := os.Hostname(); err == nil && host != "" {
						id = strings.TrimSuffix(host, ".local")
					}
					if id == "" {
						id = "mac"
					}
				}
				st.SyncIDInput.Set(id)
			}
			st.OtherSyncDevices.Set(otherDevices)
			st.AutoSyncStatus.Set(syncbackend.LoadAutoSyncStatus(paths.AppDir))
			st.SquirrelLogTail.Set(sqLog)
			st.SquirrelLogPath.Set(sqLogPath)
			st.SquirrelLogModTime.Set(sqLogMod)
			st.recordWatchedMtimes(paths.RimeDir)

			st.Loaded.Set(true)
			st.Loading.Set(false)
			st.appendLog("本地环境检测", formatDetectSummary(snap, rep), false)
			st.PreloadAppIcons(c, appCfg.AppRules)
			st.RefreshSystemProxy(c)
		})
	}()
}

func (st *State) applyAppearanceToDraft(cfg rime.AppearanceSettings) {
	st.DraftBaseTheme.Set(cfg.BaseThemeID)
	st.DraftLightPalette.Set(cfg.LightPalette)
	st.DraftDarkPalette.Set(cfg.DarkPalette)
	st.DraftFontFace.Set(cfg.Adjustments.FontFace)
	st.DraftFontPoint.Set(cfg.Adjustments.FontPoint)
	st.DraftLabelFontPoint.Set(cfg.Adjustments.LabelFontPoint)
	st.DraftCommentFontPoint.Set(cfg.Adjustments.CommentFontPoint)
	st.DraftCornerRadius.Set(cfg.Adjustments.CornerRadius)
	st.DraftHilitedCornerRadius.Set(cfg.Adjustments.HilitedCornerRadius)
	st.DraftBorderHeight.Set(cfg.Adjustments.BorderHeight)
	st.DraftBorderWidth.Set(cfg.Adjustments.BorderWidth)
	st.DraftSpacing.Set(cfg.Adjustments.Spacing)
	st.DraftLineSpacing.Set(cfg.Adjustments.LineSpacing)
	st.DraftShadowSize.Set(cfg.Adjustments.ShadowSize)
	st.DraftTranslucency.Set(cfg.Adjustments.Translucency)
	st.DraftLayout.Set(cfg.Adjustments.CandidateListLayout)
	st.DraftInlinePreedit.Set(cfg.Adjustments.InlinePreedit)
	st.SyncColorInputsFromDraft()
	st.AppearanceDirty.Set(false)
}

func (st *State) activeDraftPalette() rime.ThemePalette {
	if st.PreviewDark.Peek() {
		return st.DraftDarkPalette.Peek()
	}
	return st.DraftLightPalette.Peek()
}

func (st *State) SyncColorInputsFromDraft() {
	p := st.activeDraftPalette()
	backRGB, backAlpha := rime.SplitColorAlpha(p.BackColor)
	st.ColorBackInput.Set(backRGB)
	st.ColorBackAlpha.Set(backAlpha)
	st.ColorBorderInput.Set(rime.PreviewHex(p.BorderColor))
	st.ColorCandTextInput.Set(rime.PreviewHex(p.CandidateTextColor))
	st.ColorHiliteBackInput.Set(rime.PreviewHex(p.HilitedCandidateBack))
	st.ColorHiliteTextInput.Set(rime.PreviewHex(p.HilitedCandidateText))
	st.ColorLabelInput.Set(rime.PreviewHex(p.LabelColor))
	st.ColorCommentInput.Set(rime.PreviewHex(p.CommentTextColor))
}

func (st *State) UpdateActivePaletteColor(field, hexVal string) {
	norm, err := rime.NormalizeHexColor(hexVal)
	if err != nil {
		return
	}
	isDark := st.PreviewDark.Peek()
	p := st.DraftLightPalette.Peek()
	if isDark {
		p = st.DraftDarkPalette.Peek()
	}
	switch field {
	case "back":
		if joined, err := rime.JoinColorAlpha(norm, st.ColorBackAlpha.Peek()); err == nil {
			p.BackColor = joined
			p.HilitedBackColor = joined
		}
	case "border":
		p.BorderColor = norm
	case "candidate_text":
		p.CandidateTextColor = norm
		p.HilitedTextColor = norm
	case "hilited_back":
		p.HilitedCandidateBack = norm
	case "hilited_text":
		p.HilitedCandidateText = norm
	case "label":
		p.LabelColor = norm
	case "comment":
		p.CommentTextColor = norm
		p.TextColor = norm
	}
	if !strings.Contains(p.Name, "自定义") {
		if isDark {
			p.Name = "鼠管家自定义 Dark"
		} else {
			p.Name = "鼠管家自定义 Light"
		}
	}
	if isDark {
		st.DraftDarkPalette.Set(p)
	} else {
		st.DraftLightPalette.Set(p)
	}
	st.DraftBaseTheme.Set("custom")
	st.AppearanceDirty.Set(true)
}

func (st *State) UpdateBackAlpha(alphaPct int) {
	if alphaPct < 50 {
		alphaPct = 50
	}
	if alphaPct > 100 {
		alphaPct = 100
	}
	st.ColorBackAlpha.Set(alphaPct)
	isDark := st.PreviewDark.Peek()
	p := st.DraftLightPalette.Peek()
	if isDark {
		p = st.DraftDarkPalette.Peek()
	}
	backRGB, _ := rime.SplitColorAlpha(p.BackColor)
	if joined, err := rime.JoinColorAlpha(backRGB, alphaPct); err == nil {
		p.BackColor = joined
		p.HilitedBackColor = joined
	}
	if isDark {
		st.DraftDarkPalette.Set(p)
	} else {
		st.DraftLightPalette.Set(p)
	}
	st.AppearanceDirty.Set(true)
}

func (st *State) SelectPresetTheme(id string) {
	t := rime.FindBuiltinTheme(id)
	st.DraftBaseTheme.Set(t.ID)
	st.DraftLightPalette.Set(t.Light)
	st.DraftDarkPalette.Set(t.Dark)
	st.SyncColorInputsFromDraft()
	st.AppearanceDirty.Set(true)
}

func (st *State) ResetLayoutAdjustmentsToDefault() {
	def := rime.DefaultThemeAdjustments()
	st.DraftFontFace.Set(def.FontFace)
	st.DraftFontPoint.Set(def.FontPoint)
	st.DraftLabelFontPoint.Set(def.LabelFontPoint)
	st.DraftCommentFontPoint.Set(def.CommentFontPoint)
	st.DraftCornerRadius.Set(def.CornerRadius)
	st.DraftHilitedCornerRadius.Set(def.HilitedCornerRadius)
	st.DraftBorderHeight.Set(def.BorderHeight)
	st.DraftBorderWidth.Set(def.BorderWidth)
	st.DraftSpacing.Set(def.Spacing)
	st.DraftLineSpacing.Set(def.LineSpacing)
	st.DraftShadowSize.Set(def.ShadowSize)
	st.DraftTranslucency.Set(def.Translucency)
	st.DraftLayout.Set(def.CandidateListLayout)
	st.DraftInlinePreedit.Set(def.InlinePreedit)
	st.AppearanceDirty.Set(true)
}

func (st *State) currentDraftAdjustments() rime.ThemeAdjustments {
	return rime.ThemeAdjustments{
		FontFace:            strings.TrimSpace(st.DraftFontFace.Peek()),
		FontPoint:           st.DraftFontPoint.Peek(),
		LabelFontPoint:      st.DraftLabelFontPoint.Peek(),
		CommentFontPoint:    st.DraftCommentFontPoint.Peek(),
		CornerRadius:        st.DraftCornerRadius.Peek(),
		HilitedCornerRadius: st.DraftHilitedCornerRadius.Peek(),
		BorderHeight:        st.DraftBorderHeight.Peek(),
		BorderWidth:         st.DraftBorderWidth.Peek(),
		Spacing:             st.DraftSpacing.Peek(),
		LineSpacing:         st.DraftLineSpacing.Peek(),
		ShadowSize:          st.DraftShadowSize.Peek(),
		Translucency:        st.DraftTranslucency.Peek(),
		CandidateListLayout: st.DraftLayout.Peek(),
		InlinePreedit:       st.DraftInlinePreedit.Peek(),
	}
}

func (st *State) StartConfigWatcher(c *ui.Context) func() {
	stopCh := make(chan struct{})
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				if st.checkWatchedMtimesChanged(st.Paths.RimeDir) {
					c.Post(func() {
						if st.Deploying.Peek() || st.Loading.Peek() || st.BusyMessage.Peek() != "" {
							return
						}
						if st.PhraseEditingLine.Peek() >= 0 || strings.TrimSpace(st.PhraseFormWord.Peek()) != "" {
							c.Toast("检测到配置文件被外部修改，保存前将进行冲突校验")
							return
						}
						st.Refresh(c)
					})
				}
			}
		}
	}()
	return func() {
		close(stopCh)
	}
}

func (st *State) recordWatchedMtimes(rimeDir string) {
	m := scanWatchedMtimes(rimeDir)
	st.watchMu.Lock()
	st.watchedMtimes = m
	st.watchMu.Unlock()
}

func (st *State) checkWatchedMtimesChanged(rimeDir string) bool {
	cur := scanWatchedMtimes(rimeDir)
	st.watchMu.Lock()
	defer st.watchMu.Unlock()
	if len(st.watchedMtimes) == 0 {
		st.watchedMtimes = cur
		return false
	}
	if len(cur) != len(st.watchedMtimes) {
		st.watchedMtimes = cur
		return true
	}
	for k, v := range cur {
		if st.watchedMtimes[k] != v {
			st.watchedMtimes = cur
			return true
		}
	}
	return false
}

func scanWatchedMtimes(rimeDir string) map[string]int64 {
	out := map[string]int64{}
	entries, err := os.ReadDir(rimeDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		lower := strings.ToLower(e.Name())
		if strings.HasSuffix(lower, ".custom.yaml") ||
			(strings.HasPrefix(lower, "custom_phrase") && strings.HasSuffix(lower, ".txt")) ||
			lower == "installation.yaml" {
			if info, serr := os.Stat(filepath.Join(rimeDir, e.Name())); serr == nil {
				out[e.Name()] = info.ModTime().UnixNano()
			}
		}
	}
	return out
}

// RunDeploy runs `Squirrel --reload` asynchronously with phased progress, App Nap disabled, and 3-state verification.
func (st *State) RunDeploy(c *ui.Context) {
	st.runDeployInternal(c, "")
}

// SwitchToSquirrelAndDeploy temporarily switches the active macOS input source to Squirrel,
// runs deploy verification, and switches back to the previous input source when finished.
func (st *State) SwitchToSquirrelAndDeploy(c *ui.Context) {
	if st.Deploying.Peek() {
		return
	}
	prev := rime.CurrentInputSourceID()
	restoreID := ""
	if prev != "" && !strings.Contains(strings.ToLower(prev), "squirrel") {
		restoreID = prev
	}
	if rime.SelectInputSourceByID("squirrel") {
		st.appendLog("切换输入源", "已临时切换到鼠须管以唤醒进程", false)
		go func() {
			time.Sleep(250 * time.Millisecond)
			c.Post(func() {
				st.runDeployInternal(c, restoreID)
			})
		}()
		return
	}
	c.Toast("未能自动切换到鼠须管，将直接尝试重新部署")
	st.runDeployInternal(c, "")
}

func (st *State) runDeployInternal(c *ui.Context, restoreInputSourceID string) {
	if st.Deploying.Peek() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.deployCancel = cancel
	st.Deploying.Set(true)
	st.DeployStage.Set("已发送部署通知 (0.0s)")
	st.HasDeployResult.Set(false)

	paths := st.Paths
	wasPending := st.PendingDeploy.Peek()
	st.appendLog("重新部署鼠须管", "准备执行 Squirrel --reload 并验证 build/ 更新…", false)

	go func() {
		defer cancel()
		res := rime.Deploy(ctx, paths, rime.DeployOptions{
			WasPending: wasPending,
			OnProgress: func(stage string, elapsed time.Duration) {
				c.Post(func() {
					st.DeployStage.Set(fmt.Sprintf("%s (%.1fs)", stage, elapsed.Seconds()))
				})
			},
		}, func(line string) {
			c.Post(func() {
				st.appendLog("Squirrel --reload", line, false)
			})
		})
		if restoreInputSourceID != "" {
			_ = rime.SelectInputSourceByID(restoreInputSourceID)
		}
		c.Post(func() {
			st.Deploying.Set(false)
			st.DeployStage.Set("")
			st.deployCancel = nil
			st.DeployResult.Set(res)
			st.deployResultGen++
			resultGen := st.deployResultGen
			st.HasDeployResult.Set(true)

			failed := res.Outcome == rime.DeployFailed
			st.appendLog("重新部署结果", res.Message+" · "+res.Detail, failed)

			switch res.Outcome {
			case rime.DeploySuccess:
				st.PendingDeploy.Set(false)
				st.RollbackCandidateID.Set("")
				c.Toast("重新部署成功，配置已生效")
				time.AfterFunc(3*time.Second, func() {
					c.Post(func() {
						if st.deployResultGen == resultGen {
							st.HasDeployResult.Set(false)
						}
					})
				})
			case rime.DeployNoChange:
				c.Toast("未检测到编译产物变化，请查看顶部提示")
			case rime.DeployCanceled:
				c.Toast("已取消重新部署")
			default:
				c.Toast("重新部署失败，请查看日志或回滚快照")
			}
			st.Refresh(c)
		})
	}()
}

// RestoreFromSyncDeviceConfirmed auto-snapshots RIME_DIR, imports *.custom.yaml and custom_phrase*.txt
// from another device's sync directory, and triggers deploy verification.
func (st *State) RestoreFromSyncDeviceConfirmed(c *ui.Context) {
	dev := st.PendingRestoreSyncDev.Peek()
	if dev.DeviceID == "" || len(dev.ConfigFiles) == 0 {
		return
	}
	if st.BusyMessage.Peek() != "" {
		return
	}
	st.BusyMessage.Set("正在创建快照并从其他设备恢复配置…")
	paths := st.Paths
	go func() {
		snapInfo, serr := snapshot.Create(paths, snapshot.CreateOptions{
			Type:    snapshot.TypeConfig,
			Trigger: snapshot.TriggerAuto,
			Reason:  "换机从同步目录恢复前",
		})
		if serr != nil {
			c.Post(func() {
				st.BusyMessage.Set("")
				c.Toast("恢复前自动快照失败：" + serr.Error())
			})
			return
		}
		n, rerr := rime.RestoreConfigsFromSyncDevice(paths, dev)
		c.Post(func() {
			st.BusyMessage.Set("")
			if rerr != nil {
				st.appendLog("换机恢复配置", rerr.Error(), true)
				c.Toast("恢复配置失败：" + rerr.Error())
				return
			}
			st.PendingDeploy.Set(true)
			st.recordWatchedMtimes(paths.RimeDir)
			st.appendLog("换机恢复配置", fmt.Sprintf("已恢复 %d 个配置文件（自动快照 %s）", n, snapInfo.ID), false)
			c.Toast(fmt.Sprintf("已导入 %d 个配置文件，正在重新部署验证…", n))
			st.RunDeploy(c)
		})
	}()
}

// --- M2: Snapshot & Rollback Actions ---

func (st *State) CreateSnapshot(c *ui.Context, typ snapshot.Type, reason string) {
	if st.BusyMessage.Peek() != "" {
		return
	}
	st.BusyMessage.Set("正在创建快照…")
	paths := st.Paths
	keep := st.SnapshotKeepCount.Peek()
	go func() {
		info, err := snapshot.Create(paths, snapshot.CreateOptions{
			Type:    typ,
			Trigger: snapshot.TriggerManual,
			Reason:  reason,
		})
		if err == nil && keep > 0 {
			_, _ = snapshot.Prune(paths, keep)
		}
		snaps, _ := snapshot.List(paths)
		c.Post(func() {
			st.BusyMessage.Set("")
			if err != nil {
				st.appendLog("创建快照", err.Error(), true)
				c.Toast("创建快照失败：" + err.Error())
				return
			}
			st.Snapshots.Set(snaps)
			st.appendLog("创建快照", fmt.Sprintf("ID=%s · %d 个文件 · %s", info.ID, info.FileCount, doctor.FormatBytes(info.TotalBytes)), false)
			c.Toast("已创建快照 " + info.ID)
		})
	}()
}

func (st *State) RestoreSnapshotByID(c *ui.Context, id string, includeUserDB bool) {
	if st.BusyMessage.Peek() != "" {
		return
	}
	st.BusyMessage.Set("正在恢复快照 " + id + "…")
	paths := st.Paths
	go func() {
		res, err := snapshot.Restore(paths, id, snapshot.RestoreOptions{
			IncludeUserDB: includeUserDB,
		})
		snaps, _ := snapshot.List(paths)
		c.Post(func() {
			st.BusyMessage.Set("")
			st.Snapshots.Set(snaps)
			if err != nil {
				st.appendLog("恢复快照 "+id, err.Error(), true)
				c.Toast("恢复失败：" + err.Error())
				return
			}
			st.RollbackCandidateID.Set("")
			st.PendingDeploy.Set(true)
			st.recordWatchedMtimes(paths.RimeDir)
			st.appendLog("恢复快照 "+id, fmt.Sprintf("已恢复 %d 个文件（恢复前自动快照：%s）", res.RestoredFiles, res.PreRestoreSnapshotID), false)
			c.Toast(fmt.Sprintf("已恢复 %d 个文件，正在自动重新部署…", res.RestoredFiles))
			st.RunDeploy(c)
		})
	}()
}

func (st *State) DeleteSnapshotConfirmed(c *ui.Context) {
	target := st.PendingDeleteSnap.Peek()
	if target.ID == "" {
		return
	}
	if err := snapshot.Delete(st.Paths, target.ID); err != nil {
		c.Toast("删除快照失败：" + err.Error())
		return
	}
	if snaps, err := snapshot.List(st.Paths); err == nil {
		st.Snapshots.Set(snaps)
	}
	st.appendLog("删除快照", target.ID, false)
	c.Toast("已删除快照 " + target.ID)
}

func (st *State) PruneSnapshots(c *ui.Context) {
	keep := st.SnapshotKeepCount.Peek()
	n, err := snapshot.Prune(st.Paths, keep)
	if err != nil {
		c.Toast("清理旧快照失败：" + err.Error())
		return
	}
	if snaps, err := snapshot.List(st.Paths); err == nil {
		st.Snapshots.Set(snaps)
	}
	if n == 0 {
		c.Toast(fmt.Sprintf("当前快照数未超过 %d 份，无需清理", keep))
	} else {
		c.Toast(fmt.Sprintf("已清理 %d 份旧快照", n))
	}
}

// --- M2: Rime-ice Check / Stage / Apply & Schema List ---

func (st *State) CheckRimeIceUpdate(c *ui.Context) {
	if st.RimeIceChecking.Peek() {
		return
	}
	st.RimeIceChecking.Set(true)
	paths := st.Paths
	st.appendLog("git ls-remote "+catalog.RimeIceRepoURL+" HEAD", "正在检查雾凇拼音上游更新…", false)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res := catalog.CheckUpdate(ctx, paths, catalog.RimeIceRepoURL)
		c.Post(func() {
			st.RimeIceChecking.Set(false)
			st.RimeIceCheck.Set(res)
			if !res.Checked {
				st.appendLog("检查雾凇更新", res.Error, true)
				c.Toast(res.Error)
				return
			}
			if res.HasUpdate {
				shortRemote := res.RemoteCommit
				if len(shortRemote) > 7 {
					shortRemote = shortRemote[:7]
				}
				st.appendLog("检查雾凇更新", "发现上游新版本 "+shortRemote, false)
				c.Toast("发现雾凇拼音新版本 " + shortRemote)
			} else {
				st.appendLog("检查雾凇更新", "当前已是最新", false)
				c.Toast("雾凇拼音已是最新版本")
			}
		})
	}()
}

func (st *State) StartRimeIceStage(c *ui.Context) {
	if st.BusyMessage.Peek() != "" || st.Deploying.Peek() {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.busyCancel = cancel
	st.BusyMessage.Set("正在下载雾凇拼音到暂存目录并对比变更…")
	st.HasUpdateReport.Set(false)
	paths := st.Paths

	go func() {
		defer cancel()
		plan, err := catalog.StageAndPlan(ctx, paths, catalog.DefaultRimeIceSource(), func(line string) {
			c.Post(func() {
				st.appendLog("雾凇暂存下载", line, false)
			})
		})
		c.Post(func() {
			st.BusyMessage.Set("")
			st.busyCancel = nil
			if err != nil {
				if errors.Is(err, context.Canceled) {
					st.appendLog("雾凇更新", "已取消下载（未改动任何本地配置）", false)
					c.Toast("已取消下载，本地配置未做任何改动")
					return
				}
				st.appendLog("雾凇暂存下载", err.Error(), true)
				c.Toast(err.Error())
				return
			}
			st.PendingUpdatePlan.Set(plan)
			st.ConfirmUpdatePlan.Set(true)
		})
	}()
}

func (st *State) CancelRimeIcePlan() {
	plan := st.PendingUpdatePlan.Peek()
	catalog.CleanupStaging(plan)
	st.PendingUpdatePlan.Set(nil)
	st.ConfirmUpdatePlan.Set(false)
}

func (st *State) ConfirmApplyRimeIceUpdate(c *ui.Context) {
	plan := st.PendingUpdatePlan.Peek()
	st.ConfirmUpdatePlan.Set(false)
	if plan == nil {
		return
	}
	st.BusyMessage.Set("正在创建更新前快照并安全复制雾凇上游文件…")
	paths := st.Paths
	keep := st.SnapshotKeepCount.Peek()

	go func() {
		rep, err := catalog.ApplyUpdatePlan(paths, plan, func(line string) {
			c.Post(func() {
				st.appendLog("雾凇更新", line, false)
			})
		})
		if err == nil && keep > 0 {
			_, _ = snapshot.Prune(paths, keep)
		}
		c.Post(func() {
			st.BusyMessage.Set("")
			st.PendingUpdatePlan.Set(nil)
			if err != nil {
				st.appendLog("应用雾凇更新", err.Error(), true)
				if rep.SnapshotID != "" {
					st.RollbackCandidateID.Set(rep.SnapshotID)
				}
				c.Toast("更新失败：" + err.Error())
				return
			}
			st.LastUpdateReport.Set(rep)
			st.updateReportGen++
			repGen := st.updateReportGen
			st.HasUpdateReport.Set(true)
			time.AfterFunc(3*time.Second, func() {
				c.Post(func() {
					if st.updateReportGen == repGen {
						st.HasUpdateReport.Set(false)
					}
				})
			})
			st.RollbackCandidateID.Set(rep.SnapshotID)
			st.PendingDeploy.Set(true)
			st.recordWatchedMtimes(paths.RimeDir)
			st.appendLog(
				"雾凇更新完成",
				fmt.Sprintf("新增 %d · 覆盖 %d · 删除 %d · 保留个人文件 %d · 快照 %s", rep.Added, rep.Overwritten, rep.Deleted, rep.Preserved, rep.SnapshotID),
				false,
			)
			c.Toast("雾凇词库已更新，正在自动重新部署验证…")
			st.RunDeploy(c)
		})
	}()
}

func (st *State) ToggleSchemaEnabled(c *ui.Context, schemaID string, enable, force bool) {
	snap := st.Snapshot.Peek()
	var enabled []string
	for _, sc := range snap.Schemas {
		if sc.Enabled {
			enabled = append(enabled, sc.ID)
		}
	}
	if enable {
		found := false
		for _, id := range enabled {
			if id == schemaID {
				found = true
				break
			}
		}
		if !found {
			enabled = append(enabled, schemaID)
		}
	} else {
		var next []string
		for _, id := range enabled {
			if id != schemaID {
				next = append(next, id)
			}
		}
		if len(next) == 0 {
			c.Toast("至少需要保留一个已启用的输入方案，无法取消最后一个")
			return
		}
		enabled = next
	}
	st.saveSchemaList(c, enabled, force)
}

func (st *State) MoveSchema(c *ui.Context, schemaID string, delta int, force bool) {
	snap := st.Snapshot.Peek()
	var enabled []string
	for _, sc := range snap.Schemas {
		if sc.Enabled {
			enabled = append(enabled, sc.ID)
		}
	}
	idx := -1
	for i, id := range enabled {
		if id == schemaID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	target := idx + delta
	if target < 0 || target >= len(enabled) {
		return
	}
	enabled[idx], enabled[target] = enabled[target], enabled[idx]
	st.saveSchemaList(c, enabled, force)
}

func (st *State) saveSchemaList(c *ui.Context, schemaIDs []string, force bool) {
	cfg := st.InputCfg.Peek()
	defCustomPath := filepath.Join(st.Paths.RimeDir, "default.custom.yaml")
	var expected *rime.FileFingerprint
	if !force {
		fp := cfg.DefaultFingerprint
		expected = &fp
	}
	newFP, err := rime.SaveSchemaList(defCustomPath, expected, schemaIDs)
	if errors.Is(err, rime.ErrExternalModified) {
		st.promptConflict("default.custom.yaml", func() { st.Refresh(c) }, func() { st.saveSchemaList(c, schemaIDs, true) })
		return
	}
	if err != nil {
		c.Toast("保存方案列表失败：" + err.Error())
		return
	}
	cfg.DefaultFingerprint = newFP
	st.InputCfg.Set(cfg)
	st.PendingDeploy.Set(true)
	st.recordWatchedMtimes(st.Paths.RimeDir)
	st.appendLog("Patch default.custom.yaml", "schema_list = ["+strings.Join(schemaIDs, ", ")+"]", false)
	c.Toast("已更新启用方案顺序（重新部署后生效）")
	st.Refresh(c)
}

// --- M2: Squirrel Install / Upgrade ---

func (st *State) OpenSquirrelDownloadPage(c *ui.Context) {
	st.appendLog("open "+rime.SquirrelOfficialDownloadURL, "正在打开鼠须管官方下载页", false)
	go func() {
		_ = exec.Command("open", rime.SquirrelOfficialDownloadURL).Run()
	}()
	c.Toast("已打开鼠须管官方下载页，安装完成后回来点「刷新」")
}

func (st *State) InstallSquirrel(c *ui.Context) {
	if st.BusyMessage.Peek() != "" {
		return
	}
	brewPath := st.Snapshot.Peek().Squirrel.BrewPath
	if brewPath == "" {
		st.OpenSquirrelDownloadPage(c)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.busyCancel = cancel
	st.BusyMessage.Set("正在通过 Homebrew 安装鼠须管（系统可能会弹出管理员密码框）…")
	home := st.Paths.HomeDir

	go func() {
		defer cancel()
		_, err := rime.InstallSquirrelViaBrew(ctx, brewPath, home, func(line string) {
			c.Post(func() { st.appendLog("brew install squirrel-app", line, false) })
		})
		c.Post(func() {
			st.BusyMessage.Set("")
			st.busyCancel = nil
			if err != nil {
				if errors.Is(err, context.Canceled) {
					c.Toast("已取消安装鼠须管")
				} else {
					st.appendLog("安装鼠须管", err.Error(), true)
					c.Toast("安装鼠须管失败，请查看日志")
				}
				return
			}
			c.Toast("鼠须管安装完成！请按向导第 2 步添加系统输入源（可能需要注销重登）")
			st.Refresh(c)
		})
	}()
}

func (st *State) UpgradeSquirrel(c *ui.Context) {
	if st.BusyMessage.Peek() != "" {
		return
	}
	brewPath := st.Snapshot.Peek().Squirrel.BrewPath
	if brewPath == "" {
		st.OpenSquirrelDownloadPage(c)
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.busyCancel = cancel
	st.BusyMessage.Set("正在创建升级前快照并通过 Homebrew 升级鼠须管…")
	paths := st.Paths

	go func() {
		defer cancel()
		snapInfo, serr := snapshot.Create(paths, snapshot.CreateOptions{
			Type:    snapshot.TypeConfig,
			Trigger: snapshot.TriggerAuto,
			Reason:  "鼠须管更新前",
		})
		if serr != nil {
			c.Post(func() {
				st.BusyMessage.Set("")
				st.busyCancel = nil
				c.Toast("升级前自动快照失败，已中止升级：" + serr.Error())
			})
			return
		}
		c.Post(func() {
			st.appendLog("鼠须管更新前快照", "已创建快照 "+snapInfo.ID, false)
		})
		_, err := rime.UpgradeSquirrelViaBrew(ctx, brewPath, paths.HomeDir, func(line string) {
			c.Post(func() { st.appendLog("brew upgrade squirrel-app", line, false) })
		})
		c.Post(func() {
			st.BusyMessage.Set("")
			st.busyCancel = nil
			if err != nil {
				if errors.Is(err, context.Canceled) {
					c.Toast("已取消升级鼠须管")
				} else {
					st.appendLog("升级鼠须管", err.Error(), true)
					c.Toast("升级鼠须管失败，请查看日志")
				}
				return
			}
			st.updateCheckedAt = time.Time{} // invalidate brew cache
			c.Toast("鼠须管升级完成，正在重新部署验证…")
			st.RunDeploy(c)
		})
	}()
}

// --- M2: Sync Settings & Manual Sync ---

func (st *State) ChooseSyncDir(c *ui.Context) {
	cur := st.SyncDirInput.Peek()
	if cur == "" {
		cur = st.Paths.HomeDir
	}
	win := st.Win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       "选择 Rime 同步目录 (sync_dir)",
			DefaultPath: cur,
			ButtonLabel: "选择目录",
			Directory:   true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		c.Post(func() {
			st.SyncDirInput.Set(paths[0])
			st.SyncDirty.Set(true)
		})
	}()
}

// NavigateToSync switches to the Backup & Sync page and highlights the sync card for 2 seconds.
func (st *State) NavigateToSync(c *ui.Context) {
	st.Page.Set(PageBackup)
	st.SyncCardHighlight.Set(true)
	time.AfterFunc(2*time.Second, func() {
		c.Post(func() {
			st.SyncCardHighlight.Set(false)
		})
	})
}

func (st *State) currentSyncBackendConfig() (syncbackend.Config, syncbackend.Credentials) {
	bType := syncbackend.BackendLocal
	switch st.SyncBackendMode.Peek() {
	case 1:
		bType = syncbackend.BackendS3
	case 2:
		bType = syncbackend.BackendWebDAV
	}
	cfg := syncbackend.Config{
		Type:         bType,
		S3Endpoint:   strings.TrimSpace(st.S3Endpoint.Peek()),
		S3Region:     strings.TrimSpace(st.S3Region.Peek()),
		S3Bucket:     strings.TrimSpace(st.S3Bucket.Peek()),
		S3Prefix:     strings.TrimSpace(st.S3Prefix.Peek()),
		S3UseSSL:     st.S3UseSSL.Peek(),
		WebDAVURL:    strings.TrimSpace(st.WebDAVURL.Peek()),
		WebDAVPrefix: strings.TrimSpace(st.WebDAVPrefix.Peek()),
	}
	creds := syncbackend.Credentials{
		S3AccessKey: strings.TrimSpace(st.S3AccessKey.Peek()),
		S3SecretKey: strings.TrimSpace(st.S3SecretKey.Peek()),
		WebDAVUser:  strings.TrimSpace(st.WebDAVUser.Peek()),
		WebDAVPass:  st.WebDAVPass.Peek(),
	}
	return cfg, creds
}

// TestSyncBackendConnection tests S3 or WebDAV connectivity using the current form inputs.
func (st *State) TestSyncBackendConnection(c *ui.Context) {
	if st.TestingConnection.Peek() {
		return
	}
	cfg, creds := st.currentSyncBackendConfig()
	if cfg.Type == syncbackend.BackendLocal {
		return
	}
	st.TestingConnection.Set(true)
	st.appendLog("测试远端同步连接", fmt.Sprintf("类型=%s", cfg.Type), false)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		client, err := syncbackend.NewRemoteClient(cfg, creds)
		if err == nil {
			err = client.TestConnection(ctx)
		}
		c.Post(func() {
			st.TestingConnection.Set(false)
			if err != nil {
				st.appendLog("测试远端同步连接", err.Error(), true)
				c.Toast("连接失败：" + err.Error())
				return
			}
			st.appendLog("测试远端同步连接", "连接成功", false)
			c.Toast("远端存储连接测试成功！")
		})
	}()
}

// EnableOrSaveAndSync runs the full one-click sync pipeline for Local, S3, or WebDAV:
// 1) Validate & save backend config + Keychain secrets -> 2) Auto-snapshot -> 3) Write installation.yaml -> 4) Sync & verify.
func (st *State) EnableOrSaveAndSync(c *ui.Context, force bool) {
	if st.BusyMessage.Peek() != "" || st.Deploying.Peek() {
		return
	}
	cfg, creds := st.currentSyncBackendConfig()
	syncDir := strings.TrimSpace(st.SyncDirInput.Peek())
	if cfg.Type == syncbackend.BackendS3 || cfg.Type == syncbackend.BackendWebDAV {
		syncDir = syncbackend.StagingDir(st.Paths.AppDir)
	} else if strings.HasPrefix(syncDir, "~/") && st.Paths.HomeDir != "" {
		syncDir = filepath.Join(st.Paths.HomeDir, strings.TrimPrefix(syncDir, "~/"))
	}
	if syncDir == "" {
		c.Toast("请先选择同步目录")
		return
	}

	instID := strings.TrimSpace(st.SyncIDInput.Peek())
	if instID == "" {
		if host, err := os.Hostname(); err == nil && host != "" {
			instID = strings.TrimSuffix(host, ".local")
		}
		if instID == "" {
			instID = "mac"
		}
		st.SyncIDInput.Set(instID)
	}

	var remoteClient syncbackend.RemoteClient
	if cfg.Type != syncbackend.BackendLocal {
		var cerr error
		remoteClient, cerr = syncbackend.NewRemoteClient(cfg, creds)
		if cerr != nil {
			c.Toast(cerr.Error())
			return
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	st.busyCancel = cancel
	st.HasSyncResult.Set(false)
	st.BusyMessage.Set("正在启用词库同步…")
	st.SyncStepStatus.Set("步骤 1/3：正在保存同步后端配置与创建快照…")
	paths := st.Paths

	go func() {
		defer cancel()

		// Save non-secret config + Keychain credentials
		if err := syncbackend.SaveConfig(paths.AppDir, cfg); err != nil {
			c.Post(func() {
				st.BusyMessage.Set("")
				st.busyCancel = nil
				st.SyncStepStatus.Set("")
				st.SyncResult.Set(rime.SyncResult{Outcome: rime.SyncFailed, Message: "保存同步后端配置失败", Detail: err.Error()})
				st.HasSyncResult.Set(true)
			})
			return
		}
		if cfg.Type != syncbackend.BackendLocal {
			if err := syncbackend.SaveCredentials(creds); err != nil {
				c.Post(func() {
					st.BusyMessage.Set("")
					st.busyCancel = nil
					st.SyncStepStatus.Set("")
					st.SyncResult.Set(rime.SyncResult{Outcome: rime.SyncFailed, Message: "保存凭证到 macOS 钥匙串失败", Detail: err.Error()})
					st.HasSyncResult.Set(true)
				})
				return
			}
		}

		// Auto-snapshot
		snapInfo, serr := snapshot.Create(paths, snapshot.CreateOptions{
			Type:    snapshot.TypeConfig,
			Trigger: snapshot.TriggerAuto,
			Reason:  "配置同步前",
		})
		if serr != nil {
			c.Post(func() {
				st.BusyMessage.Set("")
				st.busyCancel = nil
				st.SyncStepStatus.Set("")
				st.SyncResult.Set(rime.SyncResult{Outcome: rime.SyncFailed, Message: "步骤 1/3 失败：创建自动快照失败", Detail: serr.Error()})
				st.HasSyncResult.Set(true)
			})
			return
		}
		c.Post(func() {
			st.appendLog("同步前自动快照", "已创建快照 "+snapInfo.ID, false)
			st.SyncStepStatus.Set("步骤 2/3：正在写入 installation.yaml…")
		})

		// Write installation.yaml
		instPath := filepath.Join(paths.RimeDir, "installation.yaml")
		var expected *rime.FileFingerprint
		if !force {
			if fp, err := rime.ReadFingerprint(instPath); err == nil {
				expected = &fp
			}
		}
		_, werr := rime.SaveSyncSettings(instPath, expected, syncDir, instID)
		if werr != nil {
			c.Post(func() {
				st.BusyMessage.Set("")
				st.busyCancel = nil
				st.SyncStepStatus.Set("")
				if errors.Is(werr, rime.ErrExternalModified) {
					st.promptConflict("installation.yaml", func() { st.Refresh(c) }, func() { st.EnableOrSaveAndSync(c, true) })
					return
				}
				st.appendLog("保存 installation.yaml", werr.Error(), true)
				st.SyncResult.Set(rime.SyncResult{Outcome: rime.SyncFailed, Message: "步骤 2/3 失败：写入 installation.yaml 失败", Detail: werr.Error()})
				st.HasSyncResult.Set(true)
			})
			return
		}

		c.Post(func() {
			st.SyncDirty.Set(false)
			st.recordWatchedMtimes(paths.RimeDir)
			st.appendLog("保存 installation.yaml", fmt.Sprintf("mode=%s · sync_dir=%s", cfg.Type, rime.ShortPath(syncDir, paths.HomeDir)), false)
			st.SyncStepStatus.Set("步骤 3/3：正在执行首次同步并验证…")
		})

		var res rime.SyncResult
		if cfg.Type == syncbackend.BackendLocal {
			res = rime.RunSync(ctx, paths, rime.SyncOptions{
				SyncDir:        syncDir,
				InstallationID: instID,
			}, func(line string) {
				c.Post(func() { st.appendLog("Squirrel --sync", line, false) })
			})
		} else {
			summary, rerr := syncbackend.RunRemoteSync(
				ctx,
				paths,
				remoteClient,
				instID,
				func(lctx context.Context, staging string) rime.SyncResult {
					return rime.RunSync(lctx, paths, rime.SyncOptions{
						SyncDir:        staging,
						InstallationID: instID,
					}, func(line string) {
						c.Post(func() { st.appendLog("Squirrel --sync", line, false) })
					})
				},
				func(msg string) {
					c.Post(func() { st.SyncStepStatus.Set(msg) })
				},
			)
			if rerr != nil {
				if errors.Is(rerr, context.Canceled) {
					res = rime.SyncResult{Outcome: rime.SyncCanceled, Message: "已取消远端同步"}
				} else {
					res = rime.SyncResult{Outcome: rime.SyncFailed, Message: "远端同步失败", Detail: rerr.Error()}
				}
			} else {
				res = rime.SyncResult{
					Outcome: rime.SyncSuccess,
					Message: "远端双向同步成功",
					Detail:  fmt.Sprintf("拉取 %d 个文件 · 推送 %d 个文件 · 跳过未变更 %d 个", summary.Pulled, summary.Pushed, summary.Skipped),
				}
			}
		}

		c.Post(func() {
			st.BusyMessage.Set("")
			st.busyCancel = nil
			st.SyncStepStatus.Set("")
			st.setSyncResult(c, res)
			st.appendLog("词库同步结果", res.Message+" · "+res.Detail, res.Outcome == rime.SyncFailed)
			switch res.Outcome {
			case rime.SyncSuccess:
				c.Toast(res.Message)
			case rime.SyncNoChange:
				c.Toast("同步配置已保存，请查看卡片内验证提示")
			case rime.SyncCanceled:
				c.Toast("已取消同步")
			default:
				c.Toast("同步失败，请查看卡片提示或日志")
			}
			st.Refresh(c)
		})
	}()
}

func (st *State) RunSync(c *ui.Context) {
	if st.BusyMessage.Peek() != "" || st.Deploying.Peek() {
		return
	}
	snap := st.Snapshot.Peek()
	if !snap.Sync.Configured || snap.Sync.InstallationID == "" {
		c.Toast("请先启用同步")
		return
	}
	cfg, creds := st.currentSyncBackendConfig()
	if cfg.Type != syncbackend.BackendLocal {
		// Remote S3 / WebDAV bidirectional sync
		client, err := syncbackend.NewRemoteClient(cfg, creds)
		if err != nil {
			c.Toast(err.Error())
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		st.busyCancel = cancel
		st.BusyMessage.Set("正在执行远端双向同步…")
		st.HasSyncResult.Set(false)
		paths := st.Paths
		instID := snap.Sync.InstallationID

		go func() {
			defer cancel()
			summary, rerr := syncbackend.RunRemoteSync(
				ctx,
				paths,
				client,
				instID,
				func(lctx context.Context, staging string) rime.SyncResult {
					return rime.RunSync(lctx, paths, rime.SyncOptions{
						SyncDir:        staging,
						InstallationID: instID,
					}, func(line string) {
						c.Post(func() { st.appendLog("Squirrel --sync", line, false) })
					})
				},
				func(msg string) {
					c.Post(func() { st.SyncStepStatus.Set(msg) })
				},
			)
			c.Post(func() {
				st.BusyMessage.Set("")
				st.busyCancel = nil
				st.SyncStepStatus.Set("")
				var res rime.SyncResult
				if rerr != nil {
					if errors.Is(rerr, context.Canceled) {
						res = rime.SyncResult{Outcome: rime.SyncCanceled, Message: "已取消远端同步"}
					} else {
						res = rime.SyncResult{Outcome: rime.SyncFailed, Message: "远端同步失败", Detail: rerr.Error()}
					}
				} else {
					res = rime.SyncResult{
						Outcome: rime.SyncSuccess,
						Message: "远端双向同步成功",
						Detail:  fmt.Sprintf("拉取 %d 个文件 · 推送 %d 个文件 · 跳过未变更 %d 个", summary.Pulled, summary.Pushed, summary.Skipped),
					}
				}
				st.setSyncResult(c, res)
				st.appendLog("远端同步结果", res.Message+" · "+res.Detail, res.Outcome == rime.SyncFailed)
				c.Toast(res.Message)
				st.Refresh(c)
			})
		}()
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	st.busyCancel = cancel
	st.BusyMessage.Set("正在执行词库同步并验证同步目录更新…")
	st.HasSyncResult.Set(false)
	paths := st.Paths

	go func() {
		defer cancel()
		res := rime.RunSync(ctx, paths, rime.SyncOptions{
			SyncDir:        snap.Sync.SyncDir,
			InstallationID: snap.Sync.InstallationID,
		}, func(line string) {
			c.Post(func() { st.appendLog("Squirrel --sync", line, false) })
		})
		c.Post(func() {
			st.BusyMessage.Set("")
			st.busyCancel = nil
			st.setSyncResult(c, res)
			st.appendLog("词库同步结果", res.Message+" · "+res.Detail, res.Outcome == rime.SyncFailed)
			switch res.Outcome {
			case rime.SyncSuccess:
				c.Toast("词库同步成功")
			case rime.SyncNoChange:
				c.Toast("未检测到同步目录变化，请查看提示")
			case rime.SyncCanceled:
				c.Toast("已取消同步")
			default:
				c.Toast("同步失败，请查看日志")
			}
			st.Refresh(c)
		})
	}()
}

// --- M1 Input Settings Actions ---

func (st *State) SavePageSize(c *ui.Context, pageSize int, force bool) {
	if pageSize < 3 {
		pageSize = 3
	}
	if pageSize > 10 {
		pageSize = 10
	}
	cfg := st.InputCfg.Peek()
	var expected *rime.FileFingerprint
	if !force {
		fp := cfg.DefaultFingerprint
		expected = &fp
	}
	newFP, err := rime.PatchFile(cfg.DefaultCustomPath, expected, []rime.PatchOp{
		rime.SetOp("menu/page_size", pageSize),
	})
	if errors.Is(err, rime.ErrExternalModified) {
		st.promptConflict("default.custom.yaml", func() { st.Refresh(c) }, func() { st.SavePageSize(c, pageSize, true) })
		return
	}
	if err != nil {
		st.appendLog("写入 default.custom.yaml", err.Error(), true)
		c.Toast("保存每页候选数失败：" + err.Error())
		return
	}
	cfg.PageSize = pageSize
	cfg.DefaultFingerprint = newFP
	st.InputCfg.Set(cfg)
	st.PendingDeploy.Set(true)
	st.recordWatchedMtimes(st.Paths.RimeDir)
	st.appendLog("Patch default.custom.yaml", fmt.Sprintf("menu/page_size = %d", pageSize), false)
	c.Toast(fmt.Sprintf("已保存每页候选数：%d（重新部署后生效）", pageSize))
}

func (st *State) SaveShiftKey(c *ui.Context, keyName, action string, force bool) {
	cfg := st.InputCfg.Peek()
	var expected *rime.FileFingerprint
	if !force {
		fp := cfg.DefaultFingerprint
		expected = &fp
	}
	patchKey := "ascii_composer/switch_key/" + keyName
	newFP, err := rime.PatchFile(cfg.DefaultCustomPath, expected, []rime.PatchOp{
		rime.SetOp(patchKey, action),
	})
	if errors.Is(err, rime.ErrExternalModified) {
		st.promptConflict("default.custom.yaml", func() { st.Refresh(c) }, func() { st.SaveShiftKey(c, keyName, action, true) })
		return
	}
	if err != nil {
		st.appendLog("写入 default.custom.yaml", err.Error(), true)
		c.Toast("保存 Shift 行为失败：" + err.Error())
		return
	}
	if keyName == "Shift_L" {
		cfg.ShiftL = action
	} else {
		cfg.ShiftR = action
	}
	cfg.DefaultFingerprint = newFP
	st.InputCfg.Set(cfg)
	st.PendingDeploy.Set(true)
	st.recordWatchedMtimes(st.Paths.RimeDir)
	st.appendLog("Patch default.custom.yaml", fmt.Sprintf("%s = %s", patchKey, action), false)
	c.Toast("已保存 " + keyName + " 行为（重新部署后生效）")
}

func (st *State) SaveSchemaSwitch(c *ui.Context, index int, expectedName string, resetVal int, force bool) {
	cfg := st.InputCfg.Peek()
	if cfg.SchemaID == "" || cfg.SchemaCustomPath == "" {
		c.Toast("未检测到当前方案，无法修改方案开关")
		return
	}
	if err := rime.VerifySwitchIndex(st.Paths.RimeDir, cfg.SchemaID, index, expectedName); err != nil {
		st.appendLog("校验方案开关下标", err.Error(), true)
		c.Toast("方案开关顺序已变化，已自动刷新列表以防写错位")
		st.Refresh(c)
		return
	}
	var expected *rime.FileFingerprint
	if !force {
		fp := cfg.SchemaFingerprint
		expected = &fp
	}
	patchKey := fmt.Sprintf("switches/@%d/reset", index)
	newFP, err := rime.PatchFile(cfg.SchemaCustomPath, expected, []rime.PatchOp{
		rime.SetOp(patchKey, resetVal),
	})
	if errors.Is(err, rime.ErrExternalModified) {
		st.promptConflict(filepath.Base(cfg.SchemaCustomPath), func() { st.Refresh(c) }, func() {
			st.SaveSchemaSwitch(c, index, expectedName, resetVal, true)
		})
		return
	}
	if err != nil {
		st.appendLog("写入 "+filepath.Base(cfg.SchemaCustomPath), err.Error(), true)
		c.Toast("保存方案开关失败：" + err.Error())
		return
	}
	cfg.SchemaFingerprint = newFP
	for i := range cfg.Switches {
		if cfg.Switches[i].Index == index {
			cfg.Switches[i].EffectiveReset = resetVal
			cfg.Switches[i].HasOverride = true
			break
		}
	}
	st.InputCfg.Set(cfg)
	st.PendingDeploy.Set(true)
	st.recordWatchedMtimes(st.Paths.RimeDir)
	st.appendLog("Patch "+filepath.Base(cfg.SchemaCustomPath), fmt.Sprintf("%s = %d (%s)", patchKey, resetVal, expectedName), false)
	c.Toast("已更新开关「" + expectedName + "」（重新部署后生效）")
}

// --- M1 Custom Phrase Actions ---

func (st *State) SubmitPhraseForm(c *ui.Context, force bool) {
	doc := st.PhraseDoc.Peek()
	if doc == nil {
		return
	}
	word := strings.TrimSpace(st.PhraseFormWord.Peek())
	code := strings.TrimSpace(st.PhraseFormCode.Peek())
	weight := strings.TrimSpace(st.PhraseFormWeight.Peek())

	if err := rime.ValidatePhrase(word, code, weight); err != nil {
		c.Toast(err.Error())
		return
	}

	editLine := st.PhraseEditingLine.Peek()
	if dup := doc.FindDuplicate(word, code, editLine); dup >= 0 {
		st.PhraseHighlightLine.Set(dup)
		c.Toast(fmt.Sprintf("已存在相同短语「%s / %s」，已在列表中标出", word, code))
		return
	}

	backupLines := make([]rime.PhraseLine, len(doc.Lines))
	copy(backupLines, doc.Lines)

	var err error
	if editLine >= 0 {
		err = doc.UpdateEntry(editLine, word, code, weight)
	} else {
		_, err = doc.AddEntry(word, code, weight)
	}
	if err != nil {
		doc.Lines = backupLines
		c.Toast(err.Error())
		return
	}

	var expected *rime.FileFingerprint
	if !force {
		fp := doc.Fingerprint
		expected = &fp
	}
	if _, err := rime.SavePhraseDoc(doc, expected); err != nil {
		doc.Lines = backupLines
		if errors.Is(err, rime.ErrExternalModified) {
			st.promptConflict(filepath.Base(doc.Path), func() { st.Refresh(c) }, func() { st.SubmitPhraseForm(c, true) })
			return
		}
		st.appendLog("保存自定义短语", err.Error(), true)
		c.Toast("保存短语失败：" + err.Error())
		return
	}

	st.PhraseHighlightLine.Set(-1)
	st.PhraseEditingLine.Set(-1)
	st.PhraseFormWord.Set("")
	st.PhraseFormCode.Set("")
	st.PhraseFormWeight.Set("")
	st.PhraseEntries.Set(doc.Entries())
	st.PendingDeploy.Set(true)
	st.recordWatchedMtimes(st.Paths.RimeDir)
	st.appendLog("保存 "+filepath.Base(doc.Path), fmt.Sprintf("词条：%s\t%s", word, code), false)
	c.Toast("已保存短语（重新部署后生效）")
}

func (st *State) DeletePhraseConfirmed(c *ui.Context, force bool) {
	doc := st.PhraseDoc.Peek()
	target := st.PendingDeletePhrase.Peek()
	if doc == nil {
		return
	}
	backupLines := make([]rime.PhraseLine, len(doc.Lines))
	copy(backupLines, doc.Lines)

	if err := doc.DeleteEntry(target.LineIndex); err != nil {
		c.Toast(err.Error())
		return
	}
	var expected *rime.FileFingerprint
	if !force {
		fp := doc.Fingerprint
		expected = &fp
	}
	if _, err := rime.SavePhraseDoc(doc, expected); err != nil {
		doc.Lines = backupLines
		if errors.Is(err, rime.ErrExternalModified) {
			st.promptConflict(filepath.Base(doc.Path), func() { st.Refresh(c) }, func() { st.DeletePhraseConfirmed(c, true) })
			return
		}
		c.Toast("删除短语失败：" + err.Error())
		return
	}
	if st.PhraseEditingLine.Peek() == target.LineIndex {
		st.PhraseEditingLine.Set(-1)
		st.PhraseFormWord.Set("")
		st.PhraseFormCode.Set("")
		st.PhraseFormWeight.Set("")
	}
	st.PhraseEntries.Set(doc.Entries())
	st.PendingDeploy.Set(true)
	st.recordWatchedMtimes(st.Paths.RimeDir)
	st.appendLog("删除短语", fmt.Sprintf("%s (%s)", target.Word, target.Code), false)
	c.Toast("已删除短语「" + target.Word + "」（重新部署后生效）")
}

func (st *State) ImportBatchPhrases(c *ui.Context, force bool) {
	doc := st.PhraseDoc.Peek()
	if doc == nil {
		return
	}
	text := st.BatchBuf.String()
	entries, parseErrs := rime.ParseBatchImport(text)
	if len(entries) == 0 {
		if len(parseErrs) > 0 {
			c.Toast(parseErrs[0])
		} else {
			c.Toast("没有可导入的有效短语")
		}
		return
	}

	backupLines := make([]rime.PhraseLine, len(doc.Lines))
	copy(backupLines, doc.Lines)

	added, skipped := 0, 0
	for _, e := range entries {
		if doc.FindDuplicate(e.Word, e.Code, -1) >= 0 {
			skipped++
			continue
		}
		if _, err := doc.AddEntry(e.Word, e.Code, e.Weight); err == nil {
			added++
		}
	}
	if added == 0 {
		doc.Lines = backupLines
		c.Toast(fmt.Sprintf("未新增短语（%d 条重复已跳过）", skipped))
		return
	}

	var expected *rime.FileFingerprint
	if !force {
		fp := doc.Fingerprint
		expected = &fp
	}
	if _, err := rime.SavePhraseDoc(doc, expected); err != nil {
		doc.Lines = backupLines
		if errors.Is(err, rime.ErrExternalModified) {
			st.promptConflict(filepath.Base(doc.Path), func() { st.Refresh(c) }, func() { st.ImportBatchPhrases(c, true) })
			return
		}
		c.Toast("批量导入保存失败：" + err.Error())
		return
	}

	st.BatchImportOpen.Set(false)
	st.BatchBuf.Reset("")
	st.PhraseEntries.Set(doc.Entries())
	st.PendingDeploy.Set(true)
	st.recordWatchedMtimes(st.Paths.RimeDir)
	msg := fmt.Sprintf("批量导入完成：新增 %d 条，跳过重复 %d 条", added, skipped)
	if len(parseErrs) > 0 {
		msg += fmt.Sprintf("，忽略格式错误 %d 行", len(parseErrs))
	}
	st.appendLog("批量导入短语", msg, false)
	c.Toast(msg)
}

func (st *State) ExportPhrases(c *ui.Context) {
	doc := st.PhraseDoc.Peek()
	if doc == nil {
		return
	}
	content := doc.Format()
	win := st.Win
	defaultName := filepath.Base(doc.Path)
	go func() {
		outPath, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       "导出自定义短语",
			DefaultPath: defaultName,
			ButtonLabel: "导出",
		})
		if err != nil || strings.TrimSpace(outPath) == "" {
			return
		}
		werr := os.WriteFile(outPath, []byte(content), 0o644)
		c.Post(func() {
			if werr != nil {
				c.Toast("导出失败：" + werr.Error())
				return
			}
			c.Toast("已导出短语到 " + rime.ShortPath(outPath, st.Paths.HomeDir))
		})
	}()
}

// --- M1 Appearance & Per-App Rules Actions ---

func (st *State) SaveManagedTheme(c *ui.Context, force bool) {
	cfg := st.AppearanceCfg.Peek()
	var expected *rime.FileFingerprint
	if !force {
		fp := cfg.Fingerprint
		expected = &fp
	}
	adj := st.currentDraftAdjustments()
	light := st.DraftLightPalette.Peek()
	dark := st.DraftDarkPalette.Peek()
	baseID := st.DraftBaseTheme.Peek()

	// Automatically snapshot configs before applying a managed theme (red-line protection).
	if snapInfo, snapErr := snapshot.Create(st.Paths, snapshot.CreateOptions{
		Type:    snapshot.TypeConfig,
		Trigger: snapshot.TriggerAuto,
		Reason:  "应用外观主题前",
	}); snapErr == nil {
		st.appendLog("自动快照", fmt.Sprintf("已备份当前配置（%s）", snapInfo.ID), false)
		if snaps, lerr := snapshot.List(st.Paths); lerr == nil {
			st.Snapshots.Set(snaps)
		}
	}

	newFP, err := rime.ApplyManagedPalettes(cfg.SquirrelCustomPath, expected, light, dark, adj)
	if errors.Is(err, rime.ErrExternalModified) {
		st.promptConflict("squirrel.custom.yaml", func() { st.Refresh(c) }, func() { st.SaveManagedTheme(c, true) })
		return
	}
	if err != nil {
		st.appendLog("保存外观主题", err.Error(), true)
		c.Toast("保存外观设置失败：" + err.Error())
		return
	}
	cfg.Fingerprint = newFP
	cfg.UsingManaged = true
	cfg.BaseThemeID = baseID
	cfg.LightPalette = light
	cfg.DarkPalette = dark
	cfg.ColorScheme = rime.ManagedLightScheme
	cfg.ColorSchemeDark = rime.ManagedDarkScheme
	cfg.Adjustments = adj
	st.AppearanceCfg.Set(cfg)
	st.AppearanceDirty.Set(false)
	st.PendingDeploy.Set(true)
	st.recordWatchedMtimes(st.Paths.RimeDir)
	st.appendLog("Patch squirrel.custom.yaml", fmt.Sprintf("应用托管主题 %s（字号 %d / 圆角 %d / 间距 %d / %s）", light.Name, adj.FontPoint, adj.CornerRadius, adj.Spacing, adj.CandidateListLayout), false)
	c.Toast("已保存外观主题（已自动快照，重新部署后生效）")
}

func (st *State) ApplyPresetThemeImmediate(c *ui.Context, id string) {
	st.SelectPresetTheme(id)
	st.SaveManagedTheme(c, false)
}

func (st *State) ExportThemeYAML(c *ui.Context) {
	if st.Win == nil {
		return
	}
	light := st.DraftLightPalette.Peek()
	dark := st.DraftDarkPalette.Peek()
	adj := st.currentDraftAdjustments()
	data, err := rime.ExportManagedThemeYAML(light, dark, adj)
	if err != nil {
		c.Toast("生成主题 YAML 失败：" + err.Error())
		return
	}
	win := st.Win
	go func() {
		outPath, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       "导出鼠管家主题 YAML",
			DefaultPath: "squirrel-manager-theme.yaml",
			ButtonLabel: "导出",
		})
		if err != nil || strings.TrimSpace(outPath) == "" {
			return
		}
		werr := os.WriteFile(outPath, data, 0o644)
		c.Post(func() {
			if werr != nil {
				c.Toast("导出主题失败：" + werr.Error())
				return
			}
			st.appendLog("导出主题 YAML", rime.ShortPath(outPath, st.Paths.HomeDir), false)
			c.Toast("已导出主题到 " + rime.ShortPath(outPath, st.Paths.HomeDir))
		})
	}()
}

func (st *State) ImportThemeYAML(c *ui.Context) {
	if st.Win == nil {
		return
	}
	win := st.Win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       "导入鼠管家主题 YAML",
			ButtonLabel: "导入预览",
			Filters: []mygo.FileFilter{
				{Name: "YAML 主题文件", Extensions: []string{"yaml", "yml"}},
			},
		})
		if err != nil || len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
			return
		}
		sel := paths[0]
		raw, rerr := os.ReadFile(sel)
		if rerr != nil {
			c.Post(func() { c.Toast("读取文件失败：" + rerr.Error()) })
			return
		}
		light, dark, adj, perr := rime.ParseImportedThemeYAML(raw)
		c.Post(func() {
			if perr != nil {
				st.appendLog("导入主题校验失败", perr.Error(), true)
				c.Toast("主题文件不合法：" + perr.Error())
				return
			}
			st.DraftBaseTheme.Set("imported")
			st.DraftLightPalette.Set(light)
			st.DraftDarkPalette.Set(dark)
			st.DraftFontFace.Set(adj.FontFace)
			st.DraftFontPoint.Set(adj.FontPoint)
			st.DraftLabelFontPoint.Set(adj.LabelFontPoint)
			st.DraftCommentFontPoint.Set(adj.CommentFontPoint)
			st.DraftCornerRadius.Set(adj.CornerRadius)
			st.DraftHilitedCornerRadius.Set(adj.HilitedCornerRadius)
			st.DraftBorderHeight.Set(adj.BorderHeight)
			st.DraftBorderWidth.Set(adj.BorderWidth)
			st.DraftSpacing.Set(adj.Spacing)
			st.DraftLineSpacing.Set(adj.LineSpacing)
			st.DraftShadowSize.Set(adj.ShadowSize)
			st.DraftTranslucency.Set(adj.Translucency)
			st.DraftLayout.Set(adj.CandidateListLayout)
			st.DraftInlinePreedit.Set(adj.InlinePreedit)
			st.SyncColorInputsFromDraft()
			st.AppearanceDirty.Set(true)
			st.appendLog("导入主题预览", fmt.Sprintf("已载入 %s（%s），请预览后点击「应用外观设置」生效", filepath.Base(sel), light.Name), false)
			c.Toast("已载入主题到预览草稿，确认效果后点击「应用外观设置」")
		})
	}()
}

func (st *State) ExtractWallpaperTheme(c *ui.Context) {
	if st.WallpaperExtracting.Peek() {
		return
	}
	st.WallpaperExtracting.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		res, err := rime.ExtractDesktopWallpaperPalette(ctx)
		c.Post(func() {
			st.WallpaperExtracting.Set(false)
			if err != nil {
				st.appendLog("壁纸取色失败", err.Error(), true)
				c.Toast("壁纸取色失败：" + err.Error())
				return
			}
			st.DraftBaseTheme.Set("wallpaper")
			st.DraftLightPalette.Set(res.Light)
			st.DraftDarkPalette.Set(res.Dark)
			st.SyncColorInputsFromDraft()
			st.AppearanceDirty.Set(true)
			st.appendLog("壁纸取色成功", fmt.Sprintf("壁纸=%s · 主色=%s · 已生成浅/深配色草稿", filepath.Base(res.WallpaperPath), res.AccentHex), false)
			c.Toast(fmt.Sprintf("已从壁纸提取主色 %s 并生成浅/深配色，预览后点击「应用外观设置」", res.AccentHex))
		})
	}()
}

func (st *State) SwitchToUserScheme(c *ui.Context, slot, schemeID string, force bool) {
	cfg := st.AppearanceCfg.Peek()
	var expected *rime.FileFingerprint
	if !force {
		fp := cfg.Fingerprint
		expected = &fp
	}
	var lightArg, darkArg string
	slotLabel := "浅色"
	if slot == "dark" {
		darkArg = schemeID
		slotLabel = "深色"
	} else {
		lightArg = schemeID
	}
	newFP, err := rime.SelectUserScheme(cfg.SquirrelCustomPath, expected, lightArg, darkArg)
	if errors.Is(err, rime.ErrExternalModified) {
		st.promptConflict("squirrel.custom.yaml", func() { st.Refresh(c) }, func() { st.SwitchToUserScheme(c, slot, schemeID, true) })
		return
	}
	if err != nil {
		c.Toast("切换自有主题失败：" + err.Error())
		return
	}
	cfg.Fingerprint = newFP
	if slot == "dark" {
		cfg.ColorSchemeDark = schemeID
	} else {
		cfg.ColorScheme = schemeID
	}
	cfg.UsingManaged = cfg.ColorScheme == rime.ManagedLightScheme || cfg.ColorSchemeDark == rime.ManagedDarkScheme
	st.AppearanceCfg.Set(cfg)
	st.PendingDeploy.Set(true)
	st.recordWatchedMtimes(st.Paths.RimeDir)
	st.appendLog("Patch squirrel.custom.yaml", fmt.Sprintf("切换%s主题为 %s", slotLabel, schemeID), false)
	c.Toast(fmt.Sprintf("已将%s主题切换为「%s」（重新部署后生效）", slotLabel, schemeID))
}

func (st *State) SaveAppRule(c *ui.Context, bundleID string, mode rime.AppOptionMode, force bool) {
	cfg := st.AppearanceCfg.Peek()
	var expected *rime.FileFingerprint
	if !force {
		fp := cfg.Fingerprint
		expected = &fp
	}
	_, err := rime.SaveAppRule(cfg.SquirrelCustomPath, expected, bundleID, mode)
	if errors.Is(err, rime.ErrExternalModified) {
		st.promptConflict("squirrel.custom.yaml", func() { st.Refresh(c) }, func() { st.SaveAppRule(c, bundleID, mode, true) })
		return
	}
	if err != nil {
		c.Toast("保存 App 规则失败：" + err.Error())
		return
	}
	if reloaded, rerr := rime.ReadAppearanceSettings(st.Paths.RimeDir); rerr == nil {
		st.AppearanceCfg.Set(reloaded)
	}
	st.PendingDeploy.Set(true)
	st.recordWatchedMtimes(st.Paths.RimeDir)
	st.appendLog("Patch squirrel.custom.yaml", fmt.Sprintf("app_options/%s = %s", bundleID, mode), false)
	c.Toast("已更新 App 规则（重新部署后生效）")
}

func (st *State) PickAppForRule(c *ui.Context) {
	win := st.Win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      win,
			Title:       "选择 macOS 应用 (.app)",
			DefaultPath: "/Applications",
			ButtonLabel: "读取 Bundle ID",
		})
		if err != nil || len(paths) == 0 {
			return
		}
		bid, appName, rerr := rime.ReadBundleIDFromApp(context.Background(), paths[0])
		c.Post(func() {
			if rerr != nil {
				c.Toast("读取应用 Bundle ID 失败：" + rerr.Error())
				return
			}
			st.NewAppBundleID.Set(bid)
			c.Toast(fmt.Sprintf("已识别 %s（%s）", appName, bid))
		})
	}()
}

// --- Homebrew Check, System Settings, and Redacted Log Export ---

func (st *State) CheckSquirrelUpdate(c *ui.Context) {
	if st.UpdateChecking.Peek() {
		return
	}
	snap := st.Snapshot.Peek()
	if !snap.Squirrel.Installed {
		return
	}
	brewPath := snap.Squirrel.BrewPath
	sqVer := snap.Squirrel.Version
	st.UpdateChecking.Set(true)
	st.appendLog("HOMEBREW_NO_AUTO_UPDATE=1 brew outdated --cask squirrel-app", "正在检查鼠须管新版…", false)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		status, latest := rime.CheckSquirrelUpdate(ctx, brewPath)
		c.Post(func() {
			st.UpdateChecking.Set(false)
			st.updateCheckedAt = time.Now()
			st.cachedSquirrelVer = sqVer
			st.cachedUpdateStatus = status
			st.cachedLatestVersion = latest

			cur := st.Snapshot.Peek()
			cur.Squirrel.UpdateStatus = status
			cur.Squirrel.LatestVersion = latest
			rep := doctor.Evaluate(cur)
			st.Snapshot.Set(cur)
			st.Report.Set(rep)

			switch status {
			case rime.UpdateAvailable:
				st.appendLog("检查鼠须管新版", "发现新版 v"+latest, false)
				c.Toast("发现鼠须管新版 v" + latest)
			case rime.UpdateUpToDate:
				st.appendLog("检查鼠须管新版", "当前已是最新", false)
				c.Toast("鼠须管已是最新版本")
			case rime.UpdateNotBrew:
				st.appendLog("检查鼠须管新版", "当前鼠须管并非通过 Homebrew 安装，请前往官网下载页查看新版", false)
				c.Toast("非 Homebrew 安装，请前往官方下载页查看新版")
			default:
				st.appendLog("检查鼠须管新版", "未能检查新版（网络或 Homebrew 异常）", true)
				c.Toast("未能检查新版，请稍后重试")
			}
		})
	}()
}

func (st *State) OpenKeyboardSettings(c *ui.Context) {
	const target = "x-apple.systempreferences:com.apple.Keyboard-Settings.extension"
	st.appendLog("open "+target, "正在打开系统设置 → 键盘", false)
	go func() {
		err := exec.Command("open", target).Run()
		if err != nil {
			err = exec.Command("open", "/System/Applications/System Settings.app").Run()
		}
		if err != nil {
			c.Post(func() {
				c.Toast("未能自动打开系统设置，请手动前往「系统设置 → 键盘」")
			})
		}
	}()
}

func (st *State) FormatRedactedLogs() string {
	entries := st.Logs.Peek()
	if len(entries) > 30 {
		entries = entries[:30]
	}
	home := st.Paths.HomeDir
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("# %s (%s) v%s 诊断日志\n", rime.AppName, rime.AppNameEn, rime.AppVersion))
	sb.WriteString(fmt.Sprintf("# 导出时间: %s（仅含最近 %d 条操作日志）\n\n", time.Now().Format("2006-01-02 15:04:05"), len(entries)))
	sb.WriteString("## 操作日志\n")
	if len(entries) == 0 {
		sb.WriteString("（暂无日志记录）\n")
	} else {
		for _, e := range entries {
			status := "OK"
			if e.Failed {
				status = "ERR"
			}
			cmd := redactHome(e.Command, home)
			out := redactHome(e.Output, home)
			sb.WriteString(fmt.Sprintf("[%s] [%s] %s\n", e.Time, status, cmd))
			if out != "" {
				sb.WriteString("  " + strings.ReplaceAll(out, "\n", "\n  ") + "\n")
			}
		}
	}
	if sqTail := strings.TrimSpace(st.SquirrelLogTail.Peek()); sqTail != "" {
		modStr := st.SquirrelLogModTime.Peek()
		if modStr != "" {
			sb.WriteString(fmt.Sprintf("\n## 鼠须管运行日志尾部（文件更新时间: %s）\n", modStr))
		} else {
			sb.WriteString("\n## 鼠须管运行日志尾部\n")
		}
		sb.WriteString(redactHome(sqTail, home))
		sb.WriteByte('\n')
	}
	return sb.String()
}

func (st *State) CopyLogs(c *ui.Context) {
	c.WriteClipboard(st.FormatRedactedLogs())
	c.Toast("已复制脱敏后的日志到剪贴板")
}

func (st *State) ExportLogs(c *ui.Context) {
	content := st.FormatRedactedLogs()
	win := st.Win
	defaultName := "squirrel-manager-logs-" + time.Now().Format("20060102-150405") + ".txt"
	go func() {
		outPath, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       "导出脱敏日志",
			DefaultPath: defaultName,
			ButtonLabel: "导出",
		})
		if err != nil || strings.TrimSpace(outPath) == "" {
			return
		}
		werr := os.WriteFile(outPath, []byte(content), 0o644)
		c.Post(func() {
			if werr != nil {
				c.Toast("导出日志失败：" + werr.Error())
				return
			}
			c.Toast("已导出脱敏日志：" + rime.ShortPath(outPath, st.Paths.HomeDir))
		})
	}()
}

func redactHome(s, home string) string {
	if s == "" || home == "" {
		return s
	}
	return strings.ReplaceAll(s, home, "~")
}

func formatDetectSummary(snap rime.EnvironmentSnapshot, rep doctor.Report) string {
	sq := "未安装"
	if snap.Squirrel.Installed {
		sq = "v" + snap.Squirrel.Version
	}
	tisInfo := fmt.Sprintf("输入源来源=%s(总数=%d,当前=%s,鼠须管进程=%v)",
		snap.InputSource.Source, snap.InputSource.TotalEnabledCount, snap.InputSource.CurrentSourceID, snap.InputSource.SquirrelRunning)
	if snap.InputSource.TISError != "" {
		tisInfo += " TIS错误=" + snap.InputSource.TISError
	}
	return "RIME_DIR=" + rime.ShortPath(snap.Paths.RimeDir, snap.Paths.HomeDir) +
		" · 鼠须管=" + sq +
		" · 雾凇=" + snap.RimeIce.DisplayVersion() +
		" · " + tisInfo +
		" · 检查项: 正常 " + strconv.Itoa(rep.OKCount) +
		" / 警告 " + strconv.Itoa(rep.WarnCount) +
		" / 错误 " + strconv.Itoa(rep.ErrorCount)
}

func (st *State) RefreshSystemProxy(c *ui.Context) {
	go func() {
		sys := runner.DetectSystemProxy(context.Background())
		summary := sys.Summary()
		if c != nil {
			c.Post(func() {
				st.DetectedSystemProxy.Set(summary)
			})
		}
	}()
}

func (st *State) SaveProxySettings(c *ui.Context) {
	mode := runner.ProxyModeSystem
	switch st.ProxyMode.Peek() {
	case 1:
		mode = runner.ProxyModeManual
	case 2:
		mode = runner.ProxyModeDirect
	}
	cfg := runner.NetworkConfig{
		Mode:      mode,
		ManualURL: strings.TrimSpace(st.ProxyManualURL.Peek()),
	}
	if err := runner.SaveNetworkConfig(st.Paths.AppDir, cfg); err != nil {
		c.Toast("保存代理失败：" + err.Error())
		return
	}
	// Reload normalized manual URL if valid
	if mode == runner.ProxyModeManual {
		st.ProxyManualURL.Set(runner.ActiveNetworkConfig().ManualURL)
	}
	label := "跟随系统代理"
	if mode == runner.ProxyModeManual {
		label = "手动代理 " + runner.RedactProxyURL(runner.ActiveNetworkConfig().ManualURL)
	} else if mode == runner.ProxyModeDirect {
		label = "直连（不使用代理）"
	}
	st.appendLog("网络代理设置", label, false)
	c.Toast("已保存网络代理：" + label)
}

func (st *State) SaveScheduleSettings(c *ui.Context) {
	mode := syncbackend.ScheduleDaily
	if st.ScheduleMode.Peek() == 1 {
		mode = syncbackend.ScheduleInterval
	}
	cfg := syncbackend.ScheduleConfig{
		Enabled:       st.ScheduleEnabled.Peek(),
		Mode:          mode,
		Hour:          st.ScheduleHour.Peek(),
		Minute:        st.ScheduleMinute.Peek(),
		IntervalHours: st.ScheduleInterval.Peek(),
	}.Normalize()

	if err := syncbackend.ApplyLaunchAgent(st.Paths, cfg); err != nil {
		st.appendLog("定时同步设置", err.Error(), true)
		c.Toast("设置定时同步失败：" + err.Error())
		return
	}
	desc := cfg.Describe()
	st.appendLog("定时同步设置", desc+"（系统 launchd 调度，无需常驻内存）", false)
	if cfg.Enabled {
		c.Toast("已开启" + desc + "（关闭鼠管家也会按时执行）")
	} else {
		c.Toast("已关闭定时自动同步")
	}
}

// setSyncResult updates the sync banner and auto-dismisses it after 3s when Outcome == SyncSuccess.
// Errors and warnings remain visible until manually dismissed.
func (st *State) setSyncResult(c *ui.Context, res rime.SyncResult) {
	st.SyncResult.Set(res)
	st.syncResultGen++
	gen := st.syncResultGen
	st.HasSyncResult.Set(true)
	if res.Outcome == rime.SyncSuccess {
		time.AfterFunc(3*time.Second, func() {
			c.Post(func() {
				if st.syncResultGen == gen {
					st.HasSyncResult.Set(false)
				}
			})
		})
	}
}
