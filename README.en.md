<div align="center">
  <img src="resources/icon.png" width="128" alt="Squirrel Manager icon">
  <h1>Squirrel Manager · 鼠管家</h1>
  <p><a href="README.md">简体中文</a> | English</p>
</div>

A native macOS desktop app built with [MyGo](https://github.com/egoist/mygo) (`mygo/ui` Native UI) for managing the full lifecycle of the **Squirrel (Rime)** input method and **rime-ice**: guided setup from scratch, safe dictionary updates, graphical configuration, custom phrases, snapshot rollback, multi-device dictionary sync, and deploy verification.

> **It is not an input method itself.** It never intercepts keystrokes or renders the candidate window — it only manages the input method. Unofficial project, not affiliated with Squirrel / Rime / rime-ice.
> Network access is limited to GitHub (the official rime-ice repository), Homebrew, and S3/WebDAV sync endpoints you configure yourself. No telemetry, no accounts, no cloud service of its own.

## Download & install (macOS arm64)

Install with Homebrew (recommended):

```bash
brew install --cask guaqun/tap/squirrel-manager
```

Or download the latest `squirrel-manager-*-arm64.dmg` from
[Releases](https://github.com/guaqun/squirrel-manager/releases) and drag
`鼠管家.app` into Applications.

The app is not signed or notarized by Apple, so a browser download carries
the quarantine flag and first launch may claim it is "damaged" or from an
unverified developer. After dragging it into Applications, run once in Terminal:

```bash
sudo xattr -dr com.apple.quarantine "/Applications/鼠管家.app"
```

Then open it normally. No Squirrel installed yet? The in-app 4-step wizard walks you through it.

No prebuilt Windows / Linux packages yet, and those platforms are not verified on real hardware — build from source and test yourself.

## Screenshots

![Overview & Doctor](docs/screenshots/overview.png)

![Schemas & dictionaries](docs/screenshots/schemas.png)

![Input settings](docs/screenshots/input.png)

![My phrases](docs/screenshots/phrases.png)

![Appearance & keys](docs/screenshots/appearance.png)

![App rules](docs/screenshots/apprules.png)

![Backup & sync](docs/screenshots/backup.png)

![Settings](docs/screenshots/settings.png)

## Platform support

| Platform | Rime frontend | Status |
|---|---|---|
| macOS (arm64, 13+) | Squirrel | ✅ Daily use, verified on real hardware |
| macOS (Intel) | Squirrel | ⚠️ Builds from source, not yet verified on hardware |
| Windows | Weasel | 🗓 Planned (`internal/platform` abstraction already in place) |
| Linux | fcitx5-rime | 🗓 Planned |

## Why this exists (vs. Rime Desktop)

[Rime Desktop](https://github.com/oodzchen/rime-desktop) does graphical configuration and schema downloads well, but explicitly does not install Rime itself, and has no snapshot rollback or deploy verification.

**Squirrel Manager's differentiation** = **install from scratch + safe updates + rollback when things break + verifiable deploys**:
1. **4-step first-run wizard**: install Squirrel → guide and detect the system input source (Carbon TIS) → install rime-ice → redeploy and verify it took effect.
2. **Safe upgrades without wiping the directory**: rime-ice updates use a staging shallow clone with whitelist compare-and-copy. `~/Library/Rime/` is never cleared, an existing `.git/` is never damaged, and all personal patches, phrases, and user dictionaries stay protected throughout.
3. **Automatic snapshots before destructive operations**: before updates, restores, and sync-config changes. If deploy verification fails after an update, a banner offers one-click rollback to the pre-update snapshot.
4. **3-state deploy verification**: after `Squirrel --reload` (plus an immediate-delivery notification), it polls `build/*.yaml`, `build/*.bin`, and `user.yaml`, and scans newly appended Squirrel ERROR logs to distinguish success / no change detected / failure.

## Core features

- **Overview & Doctor**: 8 card-style checks (Squirrel version and Homebrew update check, system input source, Rime directory and rime-ice, patch YAML syntax/structure/duplicate keys with line numbers, deploy status, dictionary sync, phrases and user dictionary, `trash/` leftovers).
- **Schemas & dictionaries**: rime-ice update check via `git ls-remote`, staged download with a change-plan confirmation, safe copy upgrade with an update report; enable/order installed schemas (written to `default.custom.yaml → schema_list`); dictionary and script composition stats.
- **Input settings**: candidates per page (3–10), left/right Shift Chinese/English toggle behavior, dynamically parsed schema switches (index re-verified before writing to avoid misalignment).
- **My phrases (custom phrases)**: follows the `custom_phrase/user_dict` alias automatically; search, add/edit/delete (delete asks twice), duplicate word+code locating, bulk paste import, txt export; comments, blank lines, extra columns, and CRLF/LF line endings are fully preserved.
- **Appearance & keys**: theme gallery with 10 built-in light/dark paired presets (Cream Orange, Clear Blue, Matcha Jade, Sakura Blush, Violet Mist, Graphite, Nord Frost, Solarized Sand, Catppuccin, Crimson Ink) with card previews and one-click apply; custom color editor with per-element pickers and opacity, layout details (font, sizes, corner radius, borders, spacing, orientation), wallpaper color extraction, and theme YAML import/export. Manages only the `squirrel_manager_light` / `squirrel_manager_dark` blocks — your own themes are never modified or deleted, and light/dark can switch back to your themes independently; live approximate candidate-bar preview; per-app default Chinese/English rules (one-click common apps, or pick a `.app` to read its `CFBundleIdentifier`).
- **Backup & sync**:
  - Config snapshots (large dictionaries and unknown files over 2 MB excluded automatically, small `lua/` / `opencc/` scripts kept, with detail and exclusion lists) and full snapshots (including `*.userdb`, with consistency warnings and restore blocked while Squirrel is running).
  - Three sync methods: **local folder / local cloud drive** (auto-detects and recommends iCloud Drive, Nutstore, OneDrive, Dropbox, Syncthing), **S3** (native Go `minio-go`, compatible with R2 / OSS / COS / MinIO), **WebDAV** (standard HTTP `PROPFIND`/`MKCOL`/`GET`/`PUT`). S3/WebDAV credentials are stored in the macOS Keychain via the Security.framework native API — never in plaintext, never in process arguments.

### Reviewing changes and sync history

- **App rules → Configured** lists saved overrides. Choose Delete, verify the bundle ID and confirm. Only that app’s `ascii_mode` override is removed. Redeploy to apply the change. Presets remain available under Common apps.
- Enable **Preview changes before saving** in Settings to review added and removed YAML lines for schemas, input settings, appearance and app rules. This is off by default. Cancel leaves the file untouched. Saving checks again for external edits.
- **Backup & sync → Sync history** shows the last 50 manual and scheduled runs on this Mac. Each entry includes the outcome, duration, file counts and up to 20 file names. The local `sync-history.json` file excludes contents, credentials and full paths.
- **Backup & sync → Compare and restore** previews changes to current files. Choose a second snapshot as the baseline to compare their file lists. Switch back to current files to confirm a restore. If those files change after preview, compare again.

### Sync and rollback behavior

- Manual sync and scheduled macOS sync share one pipeline and run one at a time. Test directory mode skips the live Squirrel merge and reports no change.
- Saving S3 or WebDAV settings creates a separate staging directory and cache for each destination and account. Existing installations keep using their old staging directory until you save the settings again. Sync reuploads missing remote files belonging to this device.
- Updates skip identical files and preserve local edits and differing unmanaged files with matching names. Review the conflict notice before applying an update.
- Restore checks the size and SHA-256 of every selected file before writing. Restoring user dictionaries first creates a full snapshot of the current dictionaries. New update snapshots track added files so rollback can remove unchanged additions. Older snapshots lack this list and leave additions in place.

## Safety model (file classification)

All configuration changes go to the patch layer only (`*.custom.yaml`, edited via `yaml.Node` tree with comments and unknown keys preserved, symlink-aware atomic replace, external-modification conflict detection). Upstream files are never rewritten directly:

| Category | Match rule | On upstream update | In config snapshot |
|---|---|---|---|
| Upstream files | Files in the rime-ice manifest | May overwrite / delete when obsolete | Only changed items (for rollback) |
| Personal patches | `*.custom.yaml` | Never overwritten or deleted | Always backed up |
| Custom phrases | `custom_phrase*.txt` | Never overwritten or deleted | Always backed up |
| User dictionary | `*.userdb/` | Never touched | Full snapshots only |
| State files | `user.yaml`, `installation.yaml` | Not overwritten | Always backed up |
| Generated files | `build/` | Not written or deleted (read-only verification) | Not backed up |
| Unknown files | Everything else (incl. `.git/`) | Not overwritten or deleted (kept) | Small files backed up (excl. `.git/` and >2 MB) |

## Requirements

- **macOS 13+** (arm64 verified on hardware; Intel builds from source)
- **Go** `1.27.4+` (to build from source, with Xcode Command Line Tools)
- (Optional) MyGo CLI, to package the `.app` / `.dmg`:
  ```bash
  go install github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.13
  ```

## Run & build

```bash
go run .          # run directly
mygo build        # package the native installer (macOS .app/.dmg), output in build/
```

For development, point it at a copy of your Rime directory so your daily input method config stays untouched:

```bash
cp -R ~/Library/Rime /tmp/rime-copy
SQUIRREL_MANAGER_RIME_DIR=/tmp/rime-copy go run .
```

## Keyboard shortcuts

| Shortcut | Action |
|---|---|
| `Cmd + 1..7` | Switch Overview / Schemas & dictionaries / Input settings / My phrases / Appearance & keys / App rules / Backup & sync |
| `Cmd + ,` | Settings (path copy, redacted log export, about) |
| `Cmd + R` | Refresh local environment detection |
| `Cmd + D` | Redeploy and verify |

## Development & testing

The overview counts phrases. Opening the phrases page loads the full list. Leaving the page releases it unless an edit needs the original document for conflict checks. The backup page loads summaries and opens full manifests for details or comparisons. File notifications are coalesced, with a fallback check once a minute. If monitoring is unavailable, the app retries every five seconds.

```bash
go test ./...
go vet ./...
go test -run '^$' -bench . -benchmem -benchtime=5x -count=3 ./internal/app
```

The app rules page loads icons near the viewport and caches up to 64 icons. Closing a window cancels page reads and preserves phrase drafts. During a backup, sync or deployment, the window hides until the operation finishes.

On macOS, the following test opens and closes a test window 100 times with 50,000 phrases in a temporary directory, then idles for 65 seconds. It reports the Go heap after collection, goroutine count and CPU time of the test process. Native window compositing is outside its scope.

```bash
SQUIRREL_MANAGER_SOAK=1 go test -run '^TestWindowSoak$' -v -count=1 ./internal/app
```

Manual acceptance checklist: [docs/MANUAL-TEST.md](docs/MANUAL-TEST.md). Verify update/rollback features on a copy of `~/Library/Rime` before touching the real directory.

## Project structure

```text
squirrel-manager/
├── main.go                 # entry point
├── mygo.json               # MyGo packaging config
├── resources/icon.png      # app icon
├── docs/MANUAL-TEST.md     # manual acceptance checklist
└── internal/
    ├── app/                # MyGo Native UI layer (seven pages + settings)
    ├── rime/               # Rime dir detection, patch writing, deploy verification, sync config
    ├── catalog/            # rime-ice update check and safe upgrade
    ├── snapshot/           # snapshots and rollback
    ├── syncbackend/        # local folder / S3 / WebDAV sync backends and Keychain
    ├── doctor/             # health checks
    ├── platform/           # platform abstraction (reserved for Windows Weasel)
    └── runner/             # external command execution wrapper
```

## License

MIT
