package core

// NicInfo mirrors the renderer's NicInfo shape (os.networkInterfaces()-like).
type NicInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Address     string `json:"address"`
	Netmask     string `json:"netmask"`
	MAC         string `json:"mac"`
	Recommended bool   `json:"recommended"`
}

type ConfigPreview struct {
	ExternalIP    *string `json:"externalIp"`
	ServerAddress *string `json:"serverAddress"`
	TLS           bool    `json:"tls"`
	AuthMode      *string `json:"authMode"`
}

type LastExit struct {
	Code        *int    `json:"code"`
	Signal      *string `json:"signal"`
	Intentional bool    `json:"intentional"`
	At          int64   `json:"at"`
}

type ServerState struct {
	Running  bool      `json:"running"`
	URL      *string   `json:"url"`
	LastExit *LastExit `json:"lastExit"`
}

type ActiveCore struct {
	Binary  string  `json:"binary"`
	Version *string `json:"version"`
	Source  string  `json:"source"`
	Dir     *string `json:"dir"`
}

type InstalledCore struct {
	Dir     string  `json:"dir"`
	Version *string `json:"version"`
}

type BundledVersion struct {
	Version string `json:"version"`
}

type CoreStatus struct {
	Active       *ActiveCore     `json:"active"`
	Installed    []InstalledCore `json:"installed"`
	Bundled      *BundledVersion `json:"bundled"`
	MinSupported string          `json:"minSupported"`
}

type SetActiveCoreResult struct {
	Status    CoreStatus `json:"status"`
	Restarted bool       `json:"restarted"`
}

type UpdateInfo struct {
	Latest          string  `json:"latest"`
	PublishedAt     string  `json:"publishedAt"`
	AssetName       string  `json:"assetName"`
	Size            int64   `json:"size"`
	Current         *string `json:"current"`
	UpdateAvailable bool    `json:"updateAvailable"`
	CheckedAt       *int64  `json:"checkedAt,omitempty"`
}

// AppUpdateInfo describes a launcher (not kernel) release on GitHub.
type AppUpdateInfo struct {
	Current         string `json:"current"`
	Latest          string `json:"latest"`
	PublishedAt     string `json:"publishedAt"`
	AssetName       string `json:"assetName"`
	AssetURL        string `json:"assetUrl"`
	Size            int64  `json:"size"`
	UpdateAvailable bool   `json:"updateAvailable"`
	CheckedAt       *int64 `json:"checkedAt,omitempty"`
	ReleaseURL      string `json:"releaseUrl"`
	RepoURL         string `json:"repoUrl"`
}

type AppUpdateProgress struct {
	Phase   string `json:"phase"`
	Percent *int   `json:"percent"`
	Message string `json:"message,omitempty"`
}

type CoreProgress struct {
	Phase   string `json:"phase"`
	Percent *int   `json:"percent"`
	Version string `json:"version,omitempty"`
	Message string `json:"message,omitempty"`
}

type AppState struct {
	AppVersion     string         `json:"appVersion"`
	AppRepoURL     string         `json:"appRepoUrl"`
	AppUpdate      *AppUpdateInfo `json:"appUpdate"`
	Interfaces     []NicInfo      `json:"interfaces"`
	SelectedNicID  *string        `json:"selectedNicId"`
	SelectedIP     *string        `json:"selectedIp"`
	ConfigPath     string         `json:"configPath"`
	ConfigPreview  ConfigPreview  `json:"configPreview"`
	Server         ServerState    `json:"server"`
	Update         *UpdateInfo    `json:"update"`
	AutoUpdateCore bool           `json:"autoUpdateCore"`
}

type StartResult struct {
	URL    string `json:"url"`
	Port   int    `json:"port"`
	Scheme string `json:"scheme"`
}

type ConfigContent struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type CoreUpdateResult struct {
	Updated bool    `json:"updated"`
	Version *string `json:"version"`
}
