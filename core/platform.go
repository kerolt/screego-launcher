package core

import "runtime"

// Maps Go's GOOS/GOARCH onto the names used in screego release asset file
// names.

func assetPlatform() string {
	switch runtime.GOOS {
	case "windows":
		return "windows"
	default:
		return runtime.GOOS
	}
}

func assetArch() string {
	switch runtime.GOARCH {
	case "amd64":
		return "amd64"
	case "arm64":
		return "arm64"
	default:
		return runtime.GOARCH
	}
}

// assetName returns e.g. screego_1.12.6_darwin_arm64.tar.gz or
// screego_1.12.6_windows_amd64.zip.
func assetName(version string) string {
	v := version
	if len(v) > 0 && v[0] == 'v' {
		v = v[1:]
	}
	p := assetPlatform()
	ext := "tar.gz"
	if p == "windows" {
		ext = "zip"
	}
	return "screego_" + v + "_" + p + "_" + assetArch() + "." + ext
}

func binaryName() string {
	if assetPlatform() == "windows" {
		return "screego.exe"
	}
	return "screego"
}
