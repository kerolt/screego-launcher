package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// The launcher updates itself from its own GitHub releases — a different repo
// from the screego kernels (see core_manager.go).
const (
	appRepo        = "kerolt/screego-launcher"
	appReleaseAPI  = "https://api.github.com/repos/" + appRepo + "/releases/latest"
	appRepoPage    = "https://github.com/" + appRepo
	appReleasesTag = "https://github.com/" + appRepo + "/releases/tag/"
)

// AppUpdater checks the launcher's own releases and, on macOS, swaps the
// running .app bundle for the downloaded one and relaunches it.
type AppUpdater struct {
	version string
	tmpRoot string
	emit    func(AppUpdateProgress)
}

func NewAppUpdater(version string, tmpRoot string, emit func(AppUpdateProgress)) *AppUpdater {
	if emit == nil {
		emit = func(AppUpdateProgress) {}
	}
	return &AppUpdater{version: version, tmpRoot: tmpRoot, emit: emit}
}

func (u *AppUpdater) Version() string {
	return u.version
}

// resolveAppVersion prefers the version baked in at build time (ldflags) and
// falls back to the bundle's Info.plist so released apps always report the
// version a user sees in Finder.
func resolveAppVersion(injected string) string {
	if v := normalizeVersion(injected); v != "" {
		return v
	}
	if runtime.GOOS == "darwin" {
		if bundle := appBundlePath(); bundle != "" {
			if v := bundleVersion(bundle); v != "" {
				return v
			}
		}
	}
	return "unknown"
}

func normalizeVersion(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "dev" || !versionFromDirRe.MatchString(strings.TrimPrefix(value, "v")) {
		return ""
	}
	return "v" + strings.TrimPrefix(value, "v")
}

// CheckLatest resolves the newest launcher release and whether it is newer
// than the running build.
func (u *AppUpdater) CheckLatest() (AppUpdateInfo, error) {
	res, err := githubRequest(appReleaseAPI, "application/vnd.github+json")
	if err != nil {
		return AppUpdateInfo{}, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return AppUpdateInfo{}, fmt.Errorf("GitHub API responded %d", res.StatusCode)
	}
	var release latestRelease
	if err := json.NewDecoder(res.Body).Decode(&release); err != nil {
		return AppUpdateInfo{}, err
	}
	latest := strings.TrimSpace(release.TagName)
	if latest == "" {
		return AppUpdateInfo{}, errors.New("release has no tag")
	}
	asset := pickAppAsset(release.Assets)
	if asset == nil {
		return AppUpdateInfo{}, fmt.Errorf("release %s has no app archive for this platform", latest)
	}
	downloadURL := asset.BrowserDownloadURL
	if downloadURL == "" {
		downloadURL = fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", appRepo, latest, asset.Name)
	}
	return AppUpdateInfo{
		Current:         u.version,
		Latest:          latest,
		PublishedAt:     release.PublishedAt,
		AssetName:       asset.Name,
		AssetURL:        downloadURL,
		Size:            asset.Size,
		UpdateAvailable: compareSemver(latest, u.version) > 0,
		ReleaseURL:      appReleasesTag + latest,
		RepoURL:         appRepoPage,
	}, nil
}

// pickAppAsset picks the release archive that can replace this app. Asset
// names changed over time ("Screego Launcher.zip" from the current workflow,
// "Screego.Launcher-0.1.0-arm64-mac.zip" from the early Electron builds), so
// this scores candidates instead of matching one exact name.
func pickAppAsset(assets []releaseAsset) *releaseAsset {
	best := 0
	var chosen *releaseAsset
	for i := range assets {
		name := strings.ToLower(assets[i].Name)
		if !strings.HasSuffix(name, ".zip") || !strings.Contains(name, "screego") {
			continue
		}
		score := 10
		if archInName(name, runtime.GOARCH) {
			score += 8
		} else if foreignArchInName(name, runtime.GOARCH) {
			score -= 12
		}
		if platformInName(name, runtime.GOOS) {
			score += 4
		} else if foreignPlatformInName(name, runtime.GOOS) {
			score -= 8
		}
		if score > best {
			best = score
			chosen = &assets[i]
		}
	}
	return chosen
}

func archTokens(arch string) []string {
	switch arch {
	case "arm64":
		return []string{"arm64", "aarch64"}
	case "amd64":
		return []string{"amd64", "x64", "x86_64", "x86-64"}
	default:
		return []string{arch}
	}
}

func archInName(name string, arch string) bool {
	if strings.Contains(name, "universal") {
		return true
	}
	for _, token := range archTokens(arch) {
		if strings.Contains(name, token) {
			return true
		}
	}
	return false
}

func foreignArchInName(name string, arch string) bool {
	for _, other := range []string{"arm64", "aarch64", "amd64", "x64", "x86_64"} {
		if !containsToken(archTokens(arch), other) && strings.Contains(name, other) {
			return true
		}
	}
	return false
}

func platformInName(name string, goos string) bool {
	for _, token := range platformTokens(goos) {
		if strings.Contains(name, token) {
			return true
		}
	}
	return false
}

func foreignPlatformInName(name string, goos string) bool {
	for _, other := range []string{"darwin", "mac", "osx", "windows", "win64", "linux"} {
		if !containsToken(platformTokens(goos), other) && strings.Contains(name, other) {
			return true
		}
	}
	return false
}

func platformTokens(goos string) []string {
	switch goos {
	case "darwin":
		return []string{"darwin", "mac", "osx"}
	case "windows":
		return []string{"windows", "win64", "win32", "win"}
	default:
		return []string{goos}
	}
}

func containsToken(tokens []string, value string) bool {
	for _, token := range tokens {
		if token == value {
			return true
		}
	}
	return false
}

// appBundlePath returns the .app directory that contains the running
// executable, or "" when the binary is not inside a bundle (dev binary).
func appBundlePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, resolveErr := filepath.EvalSymlinks(exe); resolveErr == nil {
		exe = resolved
	}
	const marker = ".app/Contents/MacOS/"
	if idx := strings.Index(exe, marker); idx >= 0 {
		return exe[:idx+len(".app")]
	}
	return ""
}

// bundleVersion reads CFBundleShortVersionString from a bundle's Info.plist.
func bundleVersion(bundle string) string {
	plist := filepath.Join(bundle, "Contents", "Info.plist")
	out, err := exec.Command("/usr/bin/plutil", "-extract", "CFBundleShortVersionString", "raw", plist).Output()
	if err != nil {
		return ""
	}
	return normalizeVersion(strings.TrimSpace(string(out)))
}

// Install downloads the release archive, stages the .app inside it and
// schedules a detached swap script that runs once this process has exited.
// The caller is responsible for quitting the app afterwards.
func (u *AppUpdater) Install(info AppUpdateInfo) error {
	if runtime.GOOS != "darwin" {
		return errors.New("当前平台暂不支持应用内自动更新，请前往 GitHub Releases 下载最新版本")
	}
	bundle := appBundlePath()
	if bundle == "" {
		return errors.New("当前不是以 .app 包运行，无法自动更新；请前往 GitHub Releases 下载最新版本")
	}
	parent := filepath.Dir(bundle)
	if err := ensureDirWritable(parent); err != nil {
		return fmt.Errorf("应用所在目录不可写，无法自动更新：%v", err)
	}

	work, err := os.MkdirTemp(u.tmpRoot, "app-update-")
	if err != nil {
		return err
	}
	archive := filepath.Join(work, "app.zip")

	zero := 0
	u.emit(AppUpdateProgress{Phase: ProgressDownload, Percent: &zero, Message: info.Latest})
	if err := downloadURL(info.AssetURL, archive, func(percent int) {
		value := percent
		u.emit(AppUpdateProgress{Phase: ProgressDownload, Percent: &value, Message: info.Latest})
	}); err != nil {
		_ = os.RemoveAll(work)
		return err
	}

	u.emit(AppUpdateProgress{Phase: ProgressExtract, Percent: nil, Message: info.Latest})
	staged, err := stageAppBundle(archive, filepath.Join(work, "staged"))
	if err != nil {
		_ = os.RemoveAll(work)
		return err
	}
	if version := bundleVersion(staged); version != "" && compareSemver(version, info.Latest) != 0 {
		_ = os.RemoveAll(work)
		return fmt.Errorf("更新包版本不匹配：期望 %s，实际 %s", info.Latest, version)
	}

	script := filepath.Join(work, "swap.sh")
	if err := os.WriteFile(script, []byte(appSwapScript), 0o755); err != nil {
		_ = os.RemoveAll(work)
		return err
	}
	logFile := filepath.Join(work, "swap.log")
	line := fmt.Sprintf("nohup /bin/sh %s %d %s %s /usr/bin/open >%s 2>&1 &",
		shellQuote(script), os.Getpid(), shellQuote(bundle), shellQuote(staged), shellQuote(logFile))
	if err := exec.Command("/bin/sh", "-c", line).Run(); err != nil {
		_ = os.RemoveAll(work)
		return fmt.Errorf("无法启动更新进程：%v", err)
	}
	hundred := 100
	u.emit(AppUpdateProgress{Phase: ProgressDone, Percent: &hundred, Message: info.Latest})
	return nil
}

// stageAppBundle unzips the archive and returns the .app inside it.
func stageAppBundle(archive string, destDir string) (string, error) {
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	// ditto (unlike archive/zip) preserves symlinks, permissions and the
	// bundle's signature — required for a macOS .app to stay launchable.
	if out, err := exec.Command("/usr/bin/ditto", "-x", "-k", archive, destDir).CombinedOutput(); err != nil {
		return "", fmt.Errorf("解压更新包失败：%v %s", err, strings.TrimSpace(string(out)))
	}
	return findAppBundle(destDir)
}

func findAppBundle(root string) (string, error) {
	found := ""
	_ = filepath.WalkDir(root, func(current string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() && strings.HasSuffix(entry.Name(), ".app") {
			found = current
			return filepath.SkipAll
		}
		return nil
	})
	if found == "" {
		return "", errors.New("更新包里没有 .app")
	}
	return found, nil
}

// ensureDirWritable proves we can replace the bundle in place before
// downloading anything.
func ensureDirWritable(dir string) error {
	probe, err := os.CreateTemp(dir, ".screego-launcher-write-probe-")
	if err != nil {
		return err
	}
	name := probe.Name()
	_ = probe.Close()
	return os.Remove(name)
}

// cleanupAppUpdateDirs drops staging directories left behind by earlier
// updates. Directories younger than an hour are kept: the swap script may
// still be using them while the freshly updated app boots.
func cleanupAppUpdateDirs(root string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "app-update-") {
			continue
		}
		info, err := entry.Info()
		if err != nil || time.Since(info.ModTime()) < time.Hour {
			continue
		}
		_ = os.RemoveAll(filepath.Join(root, entry.Name()))
	}
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// appSwapScript runs detached after the app exits: it moves the old bundle
// aside, copies the staged one into place and reopens the app. Any failure
// restores (and reopens) the previous bundle instead of leaving the user
// without an app. $4 is the launcher command (tests pass "true").
const appSwapScript = `#!/bin/sh
set -u
pid="$1"
target="$2"
staged="$3"
launch="${4:-/usr/bin/open}"

while kill -0 "$pid" 2>/dev/null; do sleep 0.2; done
sleep 0.5

backup="$target.old-update"
rm -rf "$backup"
if ! mv "$target" "$backup"; then
  echo "cannot move $target aside"
  "$launch" "$target"
  exit 1
fi
if ! /usr/bin/ditto "$staged" "$target"; then
  echo "ditto failed, restoring previous bundle"
  rm -rf "$target"
  mv "$backup" "$target"
  "$launch" "$target"
  exit 1
fi
/usr/bin/xattr -dr com.apple.quarantine "$target" 2>/dev/null
rm -rf "$backup"
"$launch" "$target"
`

// checkedAtNow stamps a check result with the current time.
func checkedAtNow() *int64 {
	value := time.Now().UnixMilli()
	return &value
}
