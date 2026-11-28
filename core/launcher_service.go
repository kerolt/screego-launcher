package core

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

var httpURLRe = regexp.MustCompile(`^https?://`)

// LauncherService is the single Wails-bound service. Every exported method is
// available to the renderer through the generated bindings; the rest of the
// launcher logic lives in the managers it owns.
type LauncherService struct {
	app    *application.App
	window application.Window

	ready   chan struct{}
	initErr error

	quitting atomic.Bool

	mu            sync.Mutex
	runtime       RuntimePaths
	bundled       BundledPaths
	settings      *Settings
	coreManager   *CoreManager
	serverManager *ServerManager
	appUpdater    *AppUpdater
	appVersion    string
	updateInfo    *UpdateInfo
	appUpdate     *AppUpdateInfo
}

func NewLauncherService(bundled BundledPaths) *LauncherService {
	return &LauncherService{ready: make(chan struct{}), bundled: bundled}
}

// SetAppVersion injects the launcher version resolved by main (ldflags or the
// bundle's Info.plist). Call it before Run so the first state already has it.
//
//wails:ignore
func (s *LauncherService) SetAppVersion(version string) {
	s.appVersion = resolveAppVersion(version)
}

//wails:ignore
func (s *LauncherService) SetApp(app *application.App) {
	s.app = app
}

//wails:ignore
func (s *LauncherService) SetWindow(window application.Window) {
	s.window = window
}

func (s *LauncherService) ServiceStartup(_ context.Context, _ application.ServiceOptions) error {
	// Bootstrap in the background so the window can paint its loading state;
	// every bound method waits for ready before touching app state.
	go s.bootstrap()
	return nil
}

func (s *LauncherService) ServiceShutdown() error {
	s.Shutdown()
	return nil
}

func (s *LauncherService) bootstrap() {
	defer close(s.ready)

	runtime := runtimePaths()
	if err := ensureRuntimeDirs(runtime); err != nil {
		s.initErr = err
		return
	}
	settings := NewSettings(runtime.SettingsFile)

	interfaces := ListInterfaces()
	var nic *NicInfo
	selectedID := settings.Snapshot().NicID
	if selectedID != nil {
		for i := range interfaces {
			if interfaces[i].ID == *selectedID {
				nic = &interfaces[i]
				break
			}
		}
	}
	if nic == nil && len(interfaces) > 0 {
		nic = &interfaces[0]
		if err := settings.SetNicID(nic.ID); err != nil {
			s.initErr = err
			return
		}
	}
	externalIP := ""
	if nic != nil {
		externalIP = nic.Address
	}
	if err := EnsureConfigFile(runtime.ConfigFile, externalIP); err != nil {
		s.initErr = err
		return
	}

	coreManager := NewCoreManager(runtime, s.bundled, func(progress CoreProgress) {
		s.app.Event.Emit(EventCoreProgress, progress)
	})
	serverManager := NewServerManager(runtime, s.onServerEvent)
	cleanupAppUpdateDirs(runtime.TmpDir)
	appUpdater := NewAppUpdater(s.appVersion, runtime.TmpDir, func(progress AppUpdateProgress) {
		s.app.Event.Emit(EventAppUpdateProgress, progress)
	})

	s.mu.Lock()
	s.runtime = runtime
	s.settings = settings
	s.coreManager = coreManager
	s.serverManager = serverManager
	s.appUpdater = appUpdater
	s.mu.Unlock()

	// First run: copy the bundled kernel out of the (possibly read-only) app
	// binary so it can be de-quarantined and later replaced by updates.
	provision, err := coreManager.ProvisionBundledCore()
	if err != nil {
		s.initErr = err
		return
	}
	if !provision.Provisioned && coreManager.ResolveActive() == nil {
		if s.askMissingCore() != 0 {
			s.quitting.Store(true)
			s.app.Quit()
			return
		}
		if err := s.downloadInitialCore(coreManager); err != nil {
			s.showErrorBlocking("内核下载失败", err.Error())
			s.quitting.Store(true)
			s.app.Quit()
			return
		}
	}

	time.AfterFunc(1500*time.Millisecond, s.autoCheckForUpdates)
}

func (s *LauncherService) downloadInitialCore(coreManager *CoreManager) error {
	latest, err := coreManager.CheckLatest()
	if err != nil {
		return err
	}
	installed, err := coreManager.DownloadAndInstall(latest.Latest)
	if err != nil {
		return err
	}
	return coreManager.writeCurrent(currentPointer{
		Version: installed.Version,
		Dir:     installed.Dir,
		Binary:  installed.Binary,
		Source:  "downloaded",
	})
}

func (s *LauncherService) askMissingCore() int {
	dialog := s.app.Dialog.Warning().
		SetTitle("缺少内核").
		SetMessage("应用内没有自带 screego 内核\n\n打包时未包含 screego 内核（可运行 node scripts/pack-core.mjs 生成）。是否现在从 GitHub 下载最新内核？")
	download := dialog.AddButton("下载内核")
	quit := dialog.AddButton("退出")
	dialog.SetDefaultButton(download)
	dialog.SetCancelButton(quit)

	choice := make(chan int, 1)
	download.OnClick(func() {
		select {
		case choice <- 0:
		default:
		}
	})
	quit.OnClick(func() {
		select {
		case choice <- 1:
		default:
		}
	})

	dialog.Show()
	return <-choice
}

func (s *LauncherService) showErrorBlocking(title string, message string) {
	dialog := s.app.Dialog.Error().SetTitle(title).SetMessage(message)
	ok := dialog.AddButton("确定")
	dialog.SetDefaultButton(ok)

	dismissed := make(chan struct{}, 1)
	ok.OnClick(func() {
		select {
		case dismissed <- struct{}{}:
		default:
		}
	})
	dialog.Show()
	<-dismissed
}

// ---- app state ----

func (s *LauncherService) waitReady() error {
	<-s.ready
	return s.initErr
}

func (s *LauncherService) buildState() AppState {
	s.mu.Lock()
	runtime := s.runtime
	settings := s.settings
	serverManager := s.serverManager
	updateInfo := s.updateInfo
	appUpdaterUpdate := s.appUpdate
	s.mu.Unlock()

	interfaces := ListInterfaces()
	snapshot := settings.Snapshot()
	var selectedNic *NicInfo
	if snapshot.NicID != nil {
		for i := range interfaces {
			if interfaces[i].ID == *snapshot.NicID {
				selectedNic = &interfaces[i]
				break
			}
		}
	}
	var selectedIP *string
	if selectedNic != nil {
		ip := selectedNic.Address
		selectedIP = &ip
	}

	conf := ParseConfig(runtime.ConfigFile)
	preview := ConfigPreview{TLS: conf["SCREEGO_SERVER_TLS"] == "true"}
	if value, ok := conf["SCREEGO_EXTERNAL_IP"]; ok {
		preview.ExternalIP = &value
	}
	if value, ok := conf["SCREEGO_SERVER_ADDRESS"]; ok {
		preview.ServerAddress = &value
	}
	if value, ok := conf["SCREEGO_AUTH_MODE"]; ok {
		preview.AuthMode = &value
	}

	server := ServerState{}
	if serverManager != nil {
		server = serverManager.State()
	}

	var update *UpdateInfo
	if updateInfo != nil {
		copy := *updateInfo
		update = &copy
	}

	var appUpdate *AppUpdateInfo
	if appUpdaterUpdate != nil {
		copy := *appUpdaterUpdate
		appUpdate = &copy
	}

	return AppState{
		AppVersion:     s.appVersion,
		AppRepoURL:     appRepoPage,
		AppUpdate:      appUpdate,
		Interfaces:     interfaces,
		SelectedNicID:  snapshot.NicID,
		SelectedIP:     selectedIP,
		ConfigPath:     runtime.ConfigFile,
		ConfigPreview:  preview,
		Server:         server,
		Update:         update,
		AutoUpdateCore: snapshot.AutoUpdateCore,
	}
}

func (s *LauncherService) setAppUpdateInfo(info *AppUpdateInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if info == nil {
		s.appUpdate = nil
		return
	}
	copy := *info
	s.appUpdate = &copy
}

func (s *LauncherService) setUpdateInfo(info *UpdateInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if info == nil {
		s.updateInfo = nil
		return
	}
	copy := *info
	s.updateInfo = &copy
}

func (s *LauncherService) onServerEvent(channel string, payload any) {
	s.app.Event.Emit(channel, payload)
	if channel == EventServerState {
		s.app.Event.Emit(EventStateChanged, s.buildState())
	}
}

func (s *LauncherService) autoCheckForUpdates() {
	if s.quitting.Load() {
		return
	}
	s.checkKernelUpdate()
	s.checkAppUpdate()
}

// checkKernelUpdate is the silent boot-time kernel check (opt-out via
// settings.autoUpdateCore).
func (s *LauncherService) checkKernelUpdate() {
	s.mu.Lock()
	settings := s.settings
	coreManager := s.coreManager
	s.mu.Unlock()
	if settings == nil || coreManager == nil {
		return
	}
	if !settings.Snapshot().AutoUpdateCore {
		return
	}

	info, err := coreManager.CheckLatest()
	if err != nil {
		s.app.Event.Emit(EventCoreProgress, CoreProgress{
			Phase:   ProgressError,
			Percent: nil,
			Message: "检查更新失败：" + err.Error(),
		})
		return
	}
	checkedAt := time.Now().UnixMilli()
	info.CheckedAt = &checkedAt
	s.setUpdateInfo(&info)

	lastSeen := settings.Snapshot().LastSeenLatestVersion
	if info.UpdateAvailable && (lastSeen == nil || *lastSeen != info.Latest) {
		if err := settings.SetLastSeenLatestVersion(info.Latest); err != nil {
			s.app.Event.Emit(EventCoreProgress, CoreProgress{
				Phase:   ProgressError,
				Percent: nil,
				Message: "检查更新失败：" + err.Error(),
			})
			return
		}
		s.app.Event.Emit(EventCoreUpdateAvailable, info)
	}
	s.app.Event.Emit(EventStateChanged, s.buildState())
}

// checkAppUpdate looks for a newer launcher release at boot. Failures stay
// silent: a launcher update is never urgent, and the About dialog can retry.
func (s *LauncherService) checkAppUpdate() {
	s.mu.Lock()
	updater := s.appUpdater
	s.mu.Unlock()
	if updater == nil {
		return
	}
	info, err := updater.CheckLatest()
	if err != nil {
		return
	}
	info.CheckedAt = checkedAtNow()
	s.setAppUpdateInfo(&info)
	s.app.Event.Emit(EventStateChanged, s.buildState())
}

// ---- bound API ----

func (s *LauncherService) GetState() (AppState, error) {
	if err := s.waitReady(); err != nil {
		return AppState{}, err
	}
	return s.buildState(), nil
}

func (s *LauncherService) RefreshInterfaces() (AppState, error) {
	return s.GetState()
}

func (s *LauncherService) SelectNic(nicID string) (AppState, error) {
	if err := s.waitReady(); err != nil {
		return AppState{}, err
	}
	s.mu.Lock()
	settings := s.settings
	serverManager := s.serverManager
	runtime := s.runtime
	s.mu.Unlock()

	var nic *NicInfo
	interfaces := ListInterfaces()
	for i := range interfaces {
		if interfaces[i].ID == nicID {
			nic = &interfaces[i]
			break
		}
	}
	if nic == nil {
		return AppState{}, fmt.Errorf("unknown interface: %s", nicID)
	}
	if err := settings.SetNicID(nicID); err != nil {
		return AppState{}, err
	}
	if !serverManager.IsRunning() {
		if _, err := SetExternalIP(runtime.ConfigFile, nic.Address); err != nil {
			return AppState{}, err
		}
	}
	return s.buildState(), nil
}

// GetConfigContent is a redacted read: the renderer never receives the real
// SCREEGO_SECRET.
func (s *LauncherService) GetConfigContent() (ConfigContent, error) {
	if err := s.waitReady(); err != nil {
		return ConfigContent{}, err
	}
	s.mu.Lock()
	configFile := s.runtime.ConfigFile
	s.mu.Unlock()
	return ConfigContent{Path: configFile, Content: ReadConfigRedacted(configFile)}, nil
}

func (s *LauncherService) SaveConfig(content string) (AppState, error) {
	if err := s.waitReady(); err != nil {
		return AppState{}, err
	}
	s.mu.Lock()
	configFile := s.runtime.ConfigFile
	s.mu.Unlock()
	if err := WriteConfig(configFile, content); err != nil {
		return AppState{}, err
	}
	return s.buildState(), nil
}

func (s *LauncherService) OpenConfigExternal() (bool, error) {
	if err := s.waitReady(); err != nil {
		return false, err
	}
	s.mu.Lock()
	configFile := s.runtime.ConfigFile
	s.mu.Unlock()
	if err := s.app.Browser.OpenFile(configFile); err != nil {
		return false, err
	}
	return true, nil
}

func (s *LauncherService) RevealConfig() (bool, error) {
	if err := s.waitReady(); err != nil {
		return false, err
	}
	s.mu.Lock()
	configFile := s.runtime.ConfigFile
	s.mu.Unlock()
	if err := s.app.Env.OpenFileManager(configFile, true); err != nil {
		return false, err
	}
	return true, nil
}

func (s *LauncherService) StartServer() (StartResult, error) {
	if err := s.waitReady(); err != nil {
		return StartResult{}, err
	}
	return s.startWithActiveCore()
}

func (s *LauncherService) StopServer() (ServerState, error) {
	if err := s.waitReady(); err != nil {
		return ServerState{}, err
	}
	s.mu.Lock()
	serverManager := s.serverManager
	s.mu.Unlock()
	if err := serverManager.Stop(StopOptions{}); err != nil {
		return ServerState{}, err
	}
	return serverManager.State(), nil
}

func (s *LauncherService) GetLogs() (string, error) {
	if err := s.waitReady(); err != nil {
		return "", err
	}
	s.mu.Lock()
	serverManager := s.serverManager
	s.mu.Unlock()
	return serverManager.Logs(), nil
}

func (s *LauncherService) CoreStatus() (CoreStatus, error) {
	if err := s.waitReady(); err != nil {
		return CoreStatus{}, err
	}
	s.mu.Lock()
	coreManager := s.coreManager
	s.mu.Unlock()
	return coreManager.Status(), nil
}

func (s *LauncherService) CoreCheck() (UpdateInfo, error) {
	if err := s.waitReady(); err != nil {
		return UpdateInfo{}, err
	}
	s.mu.Lock()
	coreManager := s.coreManager
	s.mu.Unlock()
	info, err := coreManager.CheckLatest()
	if err != nil {
		return UpdateInfo{}, err
	}
	checkedAt := time.Now().UnixMilli()
	info.CheckedAt = &checkedAt
	s.setUpdateInfo(&info)
	return info, nil
}

func (s *LauncherService) CoreUpdate() (CoreUpdateResult, error) {
	if err := s.waitReady(); err != nil {
		return CoreUpdateResult{}, err
	}
	s.mu.Lock()
	coreManager := s.coreManager
	serverManager := s.serverManager
	s.mu.Unlock()

	result, err := coreManager.UpdateToLatest(coreServerHooks{
		IsRunning: serverManager.IsRunning,
		Stop:      serverManager.Stop,
		Start: func() error {
			_, startErr := s.startWithActiveCore()
			return startErr
		},
	})
	if err != nil {
		return CoreUpdateResult{}, err
	}
	s.setUpdateInfo(nil)
	return result, nil
}

// CheckAppUpdate asks GitHub for the newest launcher release.
func (s *LauncherService) CheckAppUpdate() (AppUpdateInfo, error) {
	if err := s.waitReady(); err != nil {
		return AppUpdateInfo{}, err
	}
	s.mu.Lock()
	updater := s.appUpdater
	s.mu.Unlock()
	if updater == nil {
		return AppUpdateInfo{}, errors.New("应用更新器未初始化")
	}
	info, err := updater.CheckLatest()
	if err != nil {
		return AppUpdateInfo{}, err
	}
	info.CheckedAt = checkedAtNow()
	s.setAppUpdateInfo(&info)
	s.app.Event.Emit(EventStateChanged, s.buildState())
	return info, nil
}

// UpdateApp downloads the newest release, stages it and quits so the swap
// script can replace this bundle and relaunch the app. It returns true when
// the app is about to restart.
func (s *LauncherService) UpdateApp() (bool, error) {
	if err := s.waitReady(); err != nil {
		return false, err
	}
	s.mu.Lock()
	updater := s.appUpdater
	s.mu.Unlock()
	if updater == nil {
		return false, errors.New("应用更新器未初始化")
	}
	info, err := updater.CheckLatest()
	if err != nil {
		return false, err
	}
	if !info.UpdateAvailable {
		info.CheckedAt = checkedAtNow()
		s.setAppUpdateInfo(&info)
		return false, nil
	}
	if err := updater.Install(info); err != nil {
		return false, err
	}
	s.setAppUpdateInfo(nil)
	// quitting must be set before Quit so the window hook does not just hide
	// the window; then the swap script takes over once this process exits.
	s.quitting.Store(true)
	go func() {
		time.Sleep(600 * time.Millisecond)
		s.app.Quit()
	}()
	return true, nil
}

func (s *LauncherService) SetActiveCore(dir string) (SetActiveCoreResult, error) {
	if err := s.waitReady(); err != nil {
		return SetActiveCoreResult{}, err
	}
	if dir == "" || strings.Contains(dir, "/") || strings.Contains(dir, "..") {
		return SetActiveCoreResult{}, errors.New("invalid core directory")
	}
	s.mu.Lock()
	coreManager := s.coreManager
	serverManager := s.serverManager
	s.mu.Unlock()

	status, err := coreManager.SetActive(dir) // validates installation
	if err != nil {
		return SetActiveCoreResult{}, err
	}
	restarted := false
	if serverManager.IsRunning() {
		if err := serverManager.Stop(StopOptions{Silent: true}); err != nil {
			return SetActiveCoreResult{}, err
		}
		// give the OS a moment to release the HTTP/TURN ports
		time.Sleep(600 * time.Millisecond)
		if _, err := s.startWithActiveCore(); err != nil {
			return SetActiveCoreResult{}, err
		}
		restarted = true
	}
	return SetActiveCoreResult{Status: status, Restarted: restarted}, nil
}

func (s *LauncherService) CoreRollbackBundled() (CoreStatus, error) {
	if err := s.waitReady(); err != nil {
		return CoreStatus{}, err
	}
	s.mu.Lock()
	coreManager := s.coreManager
	s.mu.Unlock()
	if err := coreManager.RollbackToBundled(); err != nil {
		return CoreStatus{}, err
	}
	return coreManager.Status(), nil
}

func (s *LauncherService) SetAutoUpdate(value bool) (AppState, error) {
	if err := s.waitReady(); err != nil {
		return AppState{}, err
	}
	s.mu.Lock()
	settings := s.settings
	s.mu.Unlock()
	if err := settings.SetAutoUpdateCore(value); err != nil {
		return AppState{}, err
	}
	return s.buildState(), nil
}

func (s *LauncherService) OpenLink(url string) error {
	if !httpURLRe.MatchString(url) {
		return errors.New("invalid url")
	}
	return s.app.Browser.OpenURL(url)
}

// startWithActiveCore starts screego on the currently active kernel +
// selected NIC.
func (s *LauncherService) startWithActiveCore() (StartResult, error) {
	state := s.buildState()
	if state.SelectedIP == nil || *state.SelectedIP == "" {
		return StartResult{}, errors.New("请先选择一张网卡")
	}
	s.mu.Lock()
	coreManager := s.coreManager
	serverManager := s.serverManager
	configFile := s.runtime.ConfigFile
	s.mu.Unlock()

	active := coreManager.ResolveActive()
	if active == nil {
		return StartResult{}, errors.New("没有可用的 screego 内核")
	}
	return serverManager.Start(StartOptions{
		Binary:     active.Binary,
		ExternalIP: *state.SelectedIP,
		ConfigFile: configFile,
	})
}

// ---- window lifecycle ----

//wails:ignore
func (s *LauncherService) ShowWindow() {
	window := s.window
	if window == nil {
		return
	}
	if window.IsMinimised() {
		window.UnMinimise()
	}
	window.Show()
	window.Focus()
}

//wails:ignore
func (s *LauncherService) IsQuitting() bool {
	return s.quitting.Load()
}

//wails:ignore
func (s *LauncherService) Shutdown() {
	s.quitting.Store(true)
	s.mu.Lock()
	serverManager := s.serverManager
	s.mu.Unlock()
	if serverManager != nil {
		serverManager.Dispose()
	}
}
