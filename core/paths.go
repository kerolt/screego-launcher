package core

import (
	"io/fs"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type RuntimePaths struct {
	UserData     string
	CoresDir     string
	CurrentFile  string
	TmpDir       string
	ConfigDir    string
	ConfigFile   string
	SettingsFile string
	LogsDir      string
}

func runtimePaths() RuntimePaths {
	userData := filepath.Join(application.Path(application.PathConfigHome), "Screego Launcher")
	return RuntimePaths{
		UserData:     userData,
		CoresDir:     filepath.Join(userData, "cores"),
		CurrentFile:  filepath.Join(userData, "cores", "current.json"),
		TmpDir:       filepath.Join(userData, "cores", ".tmp"),
		ConfigDir:    filepath.Join(userData, "config"),
		ConfigFile:   filepath.Join(userData, "config", "screego.config"),
		SettingsFile: filepath.Join(userData, "config", "launcher.json"),
		LogsDir:      filepath.Join(userData, "logs"),
	}
}

func ensureRuntimeDirs(p RuntimePaths) error {
	for _, dir := range []string{p.CoresDir, p.TmpDir, p.ConfigDir, p.LogsDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return nil
}

type BundledPaths struct {
	cores        fs.FS
	manifestFile string
}

// NewBundledPaths wraps the kernel shipped inside the app binary
// (assets/cores, embedded at build time).
func NewBundledPaths(cores fs.FS) BundledPaths {
	return BundledPaths{
		cores:        cores,
		manifestFile: "core-manifest.json",
	}
}
