package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/adrg/xdg"
	"github.com/probonopd/go-appimage/src/goappimage"
	"gopkg.in/ini.v1"
)

// Exercise the mtime shortcut and the actual desktop writer without starting
// main, reading an AppImage archive or launching any desktop entry.
func TestDesktopOverrideLifecycle(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	oldConfig, oldPretty, oldOverwrite := xdg.ConfigHome, ini.PrettyFormat, *overwritePtr
	t.Cleanup(func() {
		xdg.ConfigHome, ini.PrettyFormat, *overwritePtr = oldConfig, oldPretty, oldOverwrite
	})
	xdg.ConfigHome = filepath.Join(root, ".config")
	*overwritePtr = false
	conf := filepath.Join(xdg.ConfigHome, "appimaged", "overrides.d", "demo.conf")
	wrapper, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}

	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	newImage := func(version string) AppImage {
		t.Helper()
		cfg, err := ini.Load([]byte("[Desktop Entry]\nType=Application\nName=Demo\nExec=env ORIGINAL=1 demo %F\nX-AppImage-Override-Checksum=embedded\n"))
		must(err)
		base := filepath.Join(root, "Demo App-"+version)
		ai := AppImage{
			AppImage:          &goappimage.AppImage{Path: base + ".AppImage", Name: "Demo", Desktop: cfg},
			md5:               "demo-" + version,
			desktopfilepath:   base + ".desktop",
			thumbnailfilepath: base + ".png",
		}
		must(os.WriteFile(ai.Path, nil, 0700))
		// Keep the image older than both the launcher and the cached thumbnail.
		// This avoids extracting a thumbnail from our empty fixture.
		past := time.Now().Add(-time.Hour)
		must(os.Chtimes(ai.Path, past, past))
		must(os.WriteFile(ai.thumbnailfilepath, nil, 0600))
		return ai
	}

	const template = `[Match]
PathGlob=~/Demo App-*.AppImage
[Desktop Entry]
Comment=Customized
Categories=Utility;TextEditor;
[Environment]
QT_QPA_PLATFORM=%s
[Launch]
AppendArguments=--profile "two words"
`
	check := func(stage string, ai AppImage, platform string) {
		t.Helper()
		t.Log(stage)
		must(ai._integrate())
		cfg, err := ini.LoadSources(ini.LoadOptions{IgnoreInlineComment: true}, ai.desktopfilepath)
		must(err)
		entry := cfg.Section("Desktop Entry")
		want := map[string]string{
			"Name":                  "Demo",
			"Comment":               ai.Path,
			"TryExec":               wrapper,
			"X-ExecLocation":        ai.Path,
			"X-AppImage-Identifier": ai.md5,
		}
		cmd := `env ORIGINAL=1 `
		args := ""
		if platform != "" {
			want["Comment"] = "Customized"
			want["Categories"] = "Utility;TextEditor;"
			sum := sha256.Sum256([]byte(fmt.Sprintf(template, platform)))
			want[desktopOverrideChecksumKey] = fmt.Sprintf("sha256:%x", sum)
			cmd += `"QT_QPA_PLATFORM=` + platform + `" `
			args = ` --profile "two words"`
		} else if entry.HasKey(desktopOverrideChecksumKey) || entry.HasKey("Categories") {
			t.Fatal("found override metadata without an active override")
		}
		want["Exec"] = cmd + `"` + wrapper + `" wrap "` + ai.Path + `" %F` + args
		for key, value := range want {
			if got := entry.Key(key).Value(); got != value {
				t.Fatalf("%s: got %q, want %q", key, got, value)
			}
		}
		action := cfg.Section("Desktop Action OpenPortableHome").Key("Exec").Value()
		if action != `xdg-open "`+ai.Path+`.home"` {
			t.Fatalf("unexpected desktop action: %q", action)
		}
		if !desktopOverrideUpToDate(ai.desktopfilepath, findDesktopOverride(ai)) {
			t.Fatal("newly generated launcher is already stale")
		}
	}

	ai := newImage("1")
	check("default launcher", ai, "")
	must(os.MkdirAll(filepath.Dir(conf), 0700))
	must(os.WriteFile(conf, []byte(fmt.Sprintf(template, "xcb")), 0600))
	check("add override with newer launcher", ai, "xcb")

	// Give the launcher a recognizable timestamp to detect unnecessary writes.
	stamp := time.Now().Add(-time.Minute)
	must(os.Chtimes(ai.desktopfilepath, stamp, stamp))
	before, err := os.Stat(ai.desktopfilepath)
	must(err)
	check("unchanged override", ai, "xcb")
	after, err := os.Stat(ai.desktopfilepath)
	must(err)
	if !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("unchanged launcher was rewritten")
	}

	must(os.Remove(ai.desktopfilepath))
	check("regenerate missing launcher", ai, "xcb")
	must(os.WriteFile(conf, []byte(fmt.Sprintf(template, "wayland")), 0600))
	check("edit override with newer launcher", ai, "wayland")
	ai = newImage("2")
	check("match a new version by glob", ai, "wayland")
	must(os.Remove(conf))
	check("remove override with newer launcher", ai, "")
}
