package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNormalizeVersion(t *testing.T) {
	cases := map[string]string{
		"":            "",
		"dev":         "",
		"v0.2.1":      "v0.2.1",
		"0.2.1":       "v0.2.1",
		" v1.10.0 ":   "v1.10.0",
		"unknown-ish": "",
	}
	for input, want := range cases {
		if got := normalizeVersion(input); got != want {
			t.Fatalf("normalizeVersion(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestPickAppAsset(t *testing.T) {
	assets := []releaseAsset{
		{Name: "SHA256SUMS.txt"},
		{Name: "Screego Launcher.dmg"},
		{Name: "Screego Launcher-windows-amd64.zip"},
		{Name: "Screego.Launcher-0.1.0-x64-mac.zip", Size: 1},
		{Name: "Screego Launcher.zip", Size: 2},
	}
	got := pickAppAsset(assets)
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		if got == nil || got.Name != "Screego Launcher.zip" {
			t.Fatalf("expected the arm64-compatible app zip, got %+v", got)
		}
		return
	}
	if got == nil || got.Size == 0 {
		t.Fatalf("expected a zip bundle asset, got %+v", got)
	}
}

func TestStageAppBundleAndSwapScript(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("bundle swap is macOS only")
	}
	root := t.TempDir()

	makeBundle := func(dir string, version string) {
		contents := filepath.Join(dir, "Contents")
		if err := os.MkdirAll(filepath.Join(contents, "MacOS"), 0o755); err != nil {
			t.Fatal(err)
		}
		plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleShortVersionString</key><string>` + version + `</string>
</dict></plist>`
		if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(plist), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(contents, "MacOS", "Screego Launcher"), []byte("binary"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	source := filepath.Join(root, "source", "Screego Launcher.app")
	makeBundle(source, "0.2.0")
	archive := filepath.Join(root, "app.zip")
	if out, err := exec.Command("/usr/bin/ditto", "-c", "-k", "--keepParent", source, archive).CombinedOutput(); err != nil {
		t.Fatalf("zip bundle: %v %s", err, out)
	}

	staged, err := stageAppBundle(archive, filepath.Join(root, "staged"))
	if err != nil {
		t.Fatalf("stageAppBundle: %v", err)
	}
	if version := bundleVersion(staged); version != "v0.2.0" {
		t.Fatalf("staged bundle version = %q, want v0.2.0", version)
	}

	target := filepath.Join(root, "installed", "Screego Launcher.app")
	makeBundle(target, "0.1.0")

	script := filepath.Join(root, "swap.sh")
	if err := os.WriteFile(script, []byte(appSwapScript), 0o755); err != nil {
		t.Fatal(err)
	}
	// 999999 is not a running pid, so the wait loop returns immediately; "true"
	// stands in for `open` so the test never launches anything.
	if out, err := exec.Command("/bin/sh", script, "999999", target, staged, "true").CombinedOutput(); err != nil {
		t.Fatalf("swap script: %v %s", err, out)
	}
	if version := bundleVersion(target); version != "v0.2.0" {
		t.Fatalf("target version after swap = %q, want v0.2.0", version)
	}
	if _, err := os.Stat(target + ".old-update"); !os.IsNotExist(err) {
		t.Fatalf("backup bundle was left behind")
	}
}
