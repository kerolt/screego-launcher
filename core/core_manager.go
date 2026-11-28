package core

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	repo            = "screego/server"
	latestAPI       = "https://api.github.com/repos/" + repo + "/releases/latest"
	minSupportedVer = "1.10.0"
)

var (
	versionFromDirRe = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)`)
	versionOutputRe  = regexp.MustCompile(`(\d+\.\d+\.\d+)`)
)

type bundledManifestAsset struct {
	Name string `json:"name"`
	Dir  string `json:"dir"`
}

type bundledManifest struct {
	Version string                          `json:"version"`
	Assets  map[string]bundledManifestAsset `json:"assets"`
}

type bundledCore struct {
	version string
	asset   bundledManifestAsset
}

type currentPointer struct {
	Version string `json:"version"`
	Dir     string `json:"dir"`
	Binary  string `json:"binary"`
	Source  string `json:"source"`
}

type installedCore struct {
	Dir    string
	Binary string
}

type installResult struct {
	Version string
	Dir     string
	Binary  string
}

type provisionResult struct {
	Provisioned bool
	Version     string
	Reason      string
}

type releaseAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type latestRelease struct {
	TagName     string         `json:"tag_name"`
	PublishedAt string         `json:"published_at"`
	HTMLURL     string         `json:"html_url"`
	Assets      []releaseAsset `json:"assets"`
}

type CoreManager struct {
	runtime RuntimePaths
	bundled BundledPaths
	emit    func(CoreProgress)
}

func NewCoreManager(runtime RuntimePaths, bundled BundledPaths, emit func(CoreProgress)) *CoreManager {
	if emit == nil {
		emit = func(CoreProgress) {}
	}
	return &CoreManager{runtime: runtime, bundled: bundled, emit: emit}
}

func compareSemver(a string, b string) int {
	pa := semverParts(a)
	pb := semverParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] - pb[i]
		}
	}
	return 0
}

func semverParts(v string) [3]int {
	v = strings.TrimPrefix(v, "v")
	parts := strings.Split(v, ".")
	var result [3]int
	for i := 0; i < 3; i++ {
		if i < len(parts) {
			n, _ := strconv.Atoi(parts[i])
			result[i] = n
		}
	}
	return result
}

func parseVersionFromDir(dir string) string {
	m := versionFromDirRe.FindStringSubmatch(dir)
	if len(m) < 2 {
		return ""
	}
	return "v" + m[1]
}

// ---- bundled core ----

func (m *CoreManager) bundledCore() *bundledCore {
	raw, err := fs.ReadFile(m.bundled.cores, m.bundled.manifestFile)
	if err != nil {
		return nil // dev environment without a packed core
	}
	var manifest bundledManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil
	}
	key := assetPlatform() + "-" + assetArch()
	asset, ok := manifest.Assets[key]
	if !ok || asset.Dir == "" {
		return nil
	}
	return &bundledCore{version: manifest.Version, asset: asset}
}

// ---- installed cores ----

func (m *CoreManager) readCurrent() *currentPointer {
	raw, err := os.ReadFile(m.runtime.CurrentFile)
	if err != nil {
		return nil
	}
	var current currentPointer
	if err := json.Unmarshal(raw, &current); err != nil {
		return nil
	}
	return &current
}

func (m *CoreManager) writeCurrent(current currentPointer) error {
	data, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(m.runtime.CurrentFile, data, 0o644)
}

func (m *CoreManager) listInstalled() []installedCore {
	result := []installedCore{}
	entries, err := os.ReadDir(m.runtime.CoresDir)
	if err != nil {
		return result
	}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		binary := filepath.Join(m.runtime.CoresDir, entry.Name(), binaryName())
		if info, err := os.Stat(binary); err != nil || info.IsDir() {
			continue
		}
		result = append(result, installedCore{Dir: entry.Name(), Binary: binary})
	}
	return result
}

func sortInstalledDesc(items []installedCore) {
	sort.SliceStable(items, func(i, j int) bool {
		vi := parseVersionFromDir(items[i].Dir)
		vj := parseVersionFromDir(items[j].Dir)
		if vi != "" && vj != "" {
			return compareSemver(vi, vj) > 0
		}
		if vi != "" {
			return true // versioned dirs rank above unversioned ones
		}
		if vj != "" {
			return false
		}
		return items[i].Dir > items[j].Dir
	})
}

// ResolveActive resolves which binary `screego serve` should run, with
// fallbacks: current.json -> any installed core -> bundled core.
func (m *CoreManager) ResolveActive() *ActiveCore {
	if current := m.readCurrent(); current != nil {
		if _, err := os.Stat(current.Binary); err == nil {
			version := current.Version
			var versionPtr *string
			if version != "" {
				versionPtr = &version
			}
			var dir *string
			if current.Dir != "" {
				dirValue := current.Dir
				dir = &dirValue
			}
			return &ActiveCore{
				Binary:  current.Binary,
				Version: versionPtr,
				Source:  current.Source,
				Dir:     dir,
			}
		}
	}
	installed := m.listInstalled()
	if len(installed) > 0 {
		// sort by parsed version so directory suffixes (e.g. "-darwin-arm64")
		// can never turn compareSemver's input into NaN
		sortInstalledDesc(installed)
		latest := installed[0]
		version := parseVersionFromDir(latest.Dir)
		var versionPtr *string
		if version != "" {
			versionPtr = &version
		}
		dir := latest.Dir
		return &ActiveCore{
			Binary:  latest.Binary,
			Version: versionPtr,
			Source:  "downloaded",
			Dir:     &dir,
		}
	}
	// The bundled kernel is embedded in the app binary, so it can only be run
	// after ProvisionBundledCore has copied it into userData. There is no
	// executable filesystem path to fall back to here.
	return nil
}

// SetActive switches the active kernel to an already-installed core
// directory. The caller is responsible for restarting a running server.
func (m *CoreManager) SetActive(dir string) (CoreStatus, error) {
	var target *installedCore
	for _, core := range m.listInstalled() {
		if core.Dir == dir {
			target = &core
			break
		}
	}
	if target == nil {
		return CoreStatus{}, fmt.Errorf("未安装的内核：%s", dir)
	}
	version := parseVersionFromDir(dir)
	if version == "" {
		version = "unknown"
		if detected := m.binaryVersion(target.Binary); detected != nil {
			version = *detected
		}
	}
	source := "downloaded"
	if bundled := m.bundledCore(); bundled != nil && dir == bundled.asset.Dir {
		source = "bundled"
	}
	if err := m.writeCurrent(currentPointer{
		Version: version,
		Dir:     dir,
		Binary:  target.Binary,
		Source:  source,
	}); err != nil {
		return CoreStatus{}, err
	}
	return m.Status(), nil
}

// ProvisionBundledCore copies the bundled core into userData so quarantine
// removal and future updates never touch the read-only app binary. Safe to
// call on every boot.
func (m *CoreManager) ProvisionBundledCore() (provisionResult, error) {
	bundled := m.bundledCore()
	if bundled == nil {
		return provisionResult{Reason: "no bundled manifest"}, nil
	}
	if current := m.readCurrent(); current != nil {
		if _, err := os.Stat(current.Binary); err == nil {
			return provisionResult{Reason: "a core is already active", Version: current.Version}, nil
		}
	}
	if len(m.listInstalled()) > 0 {
		return provisionResult{Reason: "cores already installed"}, nil
	}
	if _, err := fs.Stat(m.bundled.cores, bundled.asset.Dir); err != nil {
		return provisionResult{Reason: "bundled core files missing"}, nil
	}

	destDir := filepath.Join(m.runtime.CoresDir, bundled.asset.Dir)
	if err := copyFSDir(m.bundled.cores, bundled.asset.Dir, destDir, binaryName()); err != nil {
		return provisionResult{}, err
	}
	binary := filepath.Join(destDir, binaryName())
	if err := os.Chmod(binary, 0o755); err != nil {
		return provisionResult{}, err
	}
	m.dequarantine(destDir)
	if err := m.writeCurrent(currentPointer{
		Version: bundled.version,
		Dir:     bundled.asset.Dir,
		Binary:  binary,
		Source:  "bundled",
	}); err != nil {
		return provisionResult{}, err
	}
	return provisionResult{Provisioned: true, Version: bundled.version}, nil
}

// dequarantine strips the macOS quarantine attribute. Unsigned release
// binaries copied out of the app bundle (or downloaded) are quarantined by
// Gatekeeper; without this exec fails with "killed: 9".
func (m *CoreManager) dequarantine(target string) {
	if runtime.GOOS != "darwin" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "xattr", "-dr", "com.apple.quarantine", target).Run()
}

// ---- version detection ----

func (m *CoreManager) binaryVersion(binary string) *string {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "--version").Output()
	if err != nil {
		return nil
	}
	match := versionOutputRe.FindStringSubmatch(string(out))
	if len(match) < 2 {
		return nil
	}
	version := "v" + match[1]
	return &version
}

func (m *CoreManager) Status() CoreStatus {
	active := m.ResolveActive()
	installed := m.listInstalled()
	sortInstalledDesc(installed)
	installedInfo := make([]InstalledCore, 0, len(installed))
	for _, core := range installed {
		version := parseVersionFromDir(core.Dir)
		var versionPtr *string
		if version != "" {
			versionPtr = &version
		}
		installedInfo = append(installedInfo, InstalledCore{Dir: core.Dir, Version: versionPtr})
	}
	var bundledInfo *BundledVersion
	if bundled := m.bundledCore(); bundled != nil {
		bundledInfo = &BundledVersion{Version: bundled.version}
	}
	return CoreStatus{
		Active:       active,
		Installed:    installedInfo,
		Bundled:      bundledInfo,
		MinSupported: minSupportedVer,
	}
}

// ---- update flow ----

func (m *CoreManager) CheckLatest() (UpdateInfo, error) {
	res, err := githubRequest(latestAPI, "application/vnd.github+json")
	if err != nil {
		return UpdateInfo{}, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return UpdateInfo{}, fmt.Errorf("GitHub API responded %d", res.StatusCode)
	}
	var release latestRelease
	if err := json.NewDecoder(res.Body).Decode(&release); err != nil {
		return UpdateInfo{}, err
	}
	version := release.TagName
	name := assetName(version)
	var asset *releaseAsset
	for i := range release.Assets {
		if release.Assets[i].Name == name {
			asset = &release.Assets[i]
			break
		}
	}
	if asset == nil {
		return UpdateInfo{}, fmt.Errorf("release %s has no asset for this platform (%s)", version, name)
	}
	active := m.ResolveActive()
	var current *string
	if active != nil && active.Version != nil && *active.Version != "" {
		current = active.Version
	}
	updateAvailable := current == nil || compareSemver(version, *current) > 0
	return UpdateInfo{
		Latest:          version,
		PublishedAt:     release.PublishedAt,
		AssetName:       name,
		Size:            asset.Size,
		Current:         current,
		UpdateAvailable: updateAvailable,
	}, nil
}

type coreServerHooks struct {
	IsRunning func() bool
	Stop      func(options StopOptions) error
	Start     func() error
}

// UpdateToLatest downloads -> extracts -> verifies -> atomically switches
// current.json -> cleans up the old core. If anything fails the previous
// kernel stays active; a running server is restarted afterwards.
func (m *CoreManager) UpdateToLatest(server coreServerHooks) (CoreUpdateResult, error) {
	info, err := m.CheckLatest()
	if err != nil {
		return CoreUpdateResult{}, err
	}
	if !info.UpdateAvailable {
		return CoreUpdateResult{Updated: false, Version: info.Current}, nil
	}
	if compareSemver(info.Latest, minSupportedVer) < 0 {
		return CoreUpdateResult{}, fmt.Errorf(
			"screego %s is older than the minimum supported v%s", info.Latest, minSupportedVer,
		)
	}

	wasRunning := server.IsRunning()
	if wasRunning {
		if err := server.Stop(StopOptions{Silent: true}); err != nil {
			return CoreUpdateResult{}, err
		}
		// give the OS a moment to release the HTTP/TURN ports
		time.Sleep(600 * time.Millisecond)
	}

	previous := m.readCurrent()
	rollback := func() {
		// roll back to the previously working kernel
		if previous != nil {
			if _, statErr := os.Stat(previous.Binary); statErr == nil {
				_ = m.writeCurrent(*previous)
			}
		}
		if wasRunning {
			_ = server.Start() // restart after rollback failure is surfaced by the UI
		}
	}

	installed, err := m.DownloadAndInstall(info.Latest)
	if err == nil {
		if !m.verifyBinary(installed.Binary, info.Latest) {
			err = errors.New("the downloaded kernel failed its version check")
		}
	}
	if err != nil {
		rollback()
		return CoreUpdateResult{}, err
	}
	if err := m.writeCurrent(currentPointer{
		Version: installed.Version,
		Dir:     installed.Dir,
		Binary:  installed.Binary,
		Source:  "downloaded",
	}); err != nil {
		rollback()
		return CoreUpdateResult{}, err
	}
	if previous != nil && previous.Dir != installed.Dir {
		m.removeCoreDir(previous.Dir)
	}
	if wasRunning {
		if err := server.Start(); err != nil {
			rollback()
			return CoreUpdateResult{}, err
		}
	}
	return CoreUpdateResult{Updated: true, Version: &info.Latest}, nil
}

func (m *CoreManager) DownloadAndInstall(version string) (installResult, error) {
	name := assetName(version)
	url := fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", repo, version, name)
	tmpArchive := filepath.Join(m.runtime.TmpDir, fmt.Sprintf("%d-%s", time.Now().UnixMilli(), name))
	stageDir := filepath.Join(m.runtime.TmpDir, fmt.Sprintf("stage-%d", time.Now().UnixMilli()))
	dirName := fmt.Sprintf("%s-%s-%s", version, assetPlatform(), assetArch())
	finalDir := filepath.Join(m.runtime.CoresDir, dirName)
	defer os.Remove(tmpArchive)
	defer os.RemoveAll(stageDir)

	zero := 0
	m.emit(CoreProgress{Phase: ProgressDownload, Percent: &zero, Version: version})
	if err := downloadURL(url, tmpArchive, func(percent int) {
		value := percent
		m.emit(CoreProgress{Phase: ProgressDownload, Percent: &value, Version: version})
	}); err != nil {
		return installResult{}, err
	}

	m.emit(CoreProgress{Phase: ProgressExtract, Percent: nil, Version: version})
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return installResult{}, err
	}
	if err := extractArchive(tmpArchive, stageDir); err != nil {
		return installResult{}, err
	}
	found := findBinary(stageDir)
	if found == "" {
		return installResult{}, fmt.Errorf("archive %s did not contain a screego binary", name)
	}

	if err := os.RemoveAll(finalDir); err != nil {
		return installResult{}, err
	}
	if err := os.MkdirAll(finalDir, 0o755); err != nil {
		return installResult{}, err
	}
	binary := filepath.Join(finalDir, binaryName())
	if err := copyFile(found, binary, 0o755); err != nil {
		return installResult{}, err
	}
	if err := os.Chmod(binary, 0o755); err != nil {
		return installResult{}, err
	}
	m.dequarantine(finalDir)

	hundred := 100
	m.emit(CoreProgress{Phase: ProgressDone, Percent: &hundred, Version: version})
	return installResult{Version: version, Dir: dirName, Binary: binary}, nil
}

// downloadURL streams url into dest, reporting whole percent steps when the
// server sends a Content-Length. Shared by the kernel and app updaters.
func downloadURL(url string, dest string, onProgress func(int)) error {
	res, err := githubRequest(url, "application/octet-stream")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("download failed: HTTP %d", res.StatusCode)
	}

	total := int64(0)
	if header := res.Header.Get("Content-Length"); header != "" {
		total, _ = strconv.ParseInt(header, 10, 64)
	}
	file, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer file.Close()

	buf := make([]byte, 32*1024)
	var received int64
	for {
		n, readErr := res.Body.Read(buf)
		if n > 0 {
			if _, writeErr := file.Write(buf[:n]); writeErr != nil {
				return writeErr
			}
			received += int64(n)
			if total > 0 {
				onProgress(int(math.Round(float64(received) / float64(total) * 100)))
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	return nil
}

func githubRequest(url string, accept string) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "screego-launcher")
	req.Header.Set("Accept", accept)
	return http.DefaultClient.Do(req)
}

func (m *CoreManager) verifyBinary(binary string, expectedVersion string) bool {
	version := m.binaryVersion(binary)
	if version == nil {
		return false
	}
	return compareSemver(*version, expectedVersion) == 0
}

func (m *CoreManager) removeCoreDir(dir string) {
	if dir == "" {
		return
	}
	_ = os.RemoveAll(filepath.Join(m.runtime.CoresDir, dir))
}

// RollbackToBundled drops all downloaded cores; the next start falls back to
// the bundled one.
func (m *CoreManager) RollbackToBundled() error {
	bundledDir := ""
	if bundled := m.bundledCore(); bundled != nil {
		bundledDir = bundled.asset.Dir
	}
	for _, core := range m.listInstalled() {
		if core.Dir == bundledDir {
			continue
		}
		m.removeCoreDir(core.Dir)
	}
	if err := os.Remove(m.runtime.CurrentFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	_, err := m.ProvisionBundledCore()
	return err
}

// ---- filesystem helpers ----

func copyFSDir(source fs.FS, sourceDir string, destDir string, binary string) error {
	return fs.WalkDir(source, sourceDir, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(current, sourceDir), "/")
		target := filepath.Join(destDir, filepath.FromSlash(rel))
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := fs.ReadFile(source, current)
		if err != nil {
			return err
		}
		mode := fs.FileMode(0o644)
		if entry.Name() == binary {
			mode = 0o755
		}
		return os.WriteFile(target, data, mode)
	})
}

func copyFile(source string, dest string, mode fs.FileMode) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func findBinary(dir string) string {
	found := ""
	_ = filepath.WalkDir(dir, func(current string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !entry.IsDir() && entry.Name() == binaryName() {
			found = current
			return fs.SkipAll
		}
		return nil
	})
	return found
}

func extractArchive(archive string, destDir string) error {
	if strings.HasSuffix(archive, ".zip") {
		return extractZip(archive, destDir)
	}
	return extractTarGz(archive, destDir)
}

func extractTarGz(archive string, destDir string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer gz.Close()

	reader := tar.NewReader(gz)
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		target, err := archiveTarget(destDir, header.Name)
		if err != nil {
			return err
		}
		mode := fs.FileMode(header.Mode).Perm()
		if mode == 0 {
			mode = 0o644
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, reader); err != nil {
				_ = out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Symlink(header.Linkname, target)
		}
	}
	return nil
}

func extractZip(archive string, destDir string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	for _, file := range reader.File {
		target, err := archiveTarget(destDir, file.Name)
		if err != nil {
			return err
		}
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		in, err := file.Open()
		if err != nil {
			return err
		}
		mode := file.Mode().Perm()
		if mode == 0 {
			mode = 0o644
		}
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
		if err != nil {
			_ = in.Close()
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			_ = out.Close()
			_ = in.Close()
			return err
		}
		if err := out.Close(); err != nil {
			_ = in.Close()
			return err
		}
		_ = in.Close()
	}
	return nil
}

func archiveTarget(destDir string, name string) (string, error) {
	cleanDest := filepath.Clean(destDir)
	target := filepath.Join(cleanDest, filepath.FromSlash(name))
	if target != cleanDest && !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
		return "", fmt.Errorf("archive entry escapes destination: %s", name)
	}
	return target, nil
}
