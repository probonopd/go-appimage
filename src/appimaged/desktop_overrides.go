package main

import (
	"log"
	"path/filepath"
	"sort"

	"github.com/adrg/xdg"
	"github.com/probonopd/go-appimage/internal/desktopoverrides"
	"gopkg.in/ini.v1"
)

const desktopOverrideChecksumKey = "X-AppImage-Override-Checksum"

// Resolve once per integration so the checksum check and the writer use
// the same configuration. A valid match can coexist with parser warnings.
func findDesktopOverride(ai AppImage) *desktopoverrides.Override {
	o, err := desktopoverrides.Resolve(
		filepath.Join(xdg.ConfigHome, "appimaged", "overrides.d"),
		desktopoverrides.Image{Path: ai.Path, UpdateInformation: ai.updateinformation},
	)
	if err != nil {
		log.Printf("desktop override: %v", err)
	}
	return o
}

// The checksum is stored in the generated file so changing or removing an
// override invalidates the mtime-based integration shortcut in appimage.go.
func desktopOverrideUpToDate(path string, o *desktopoverrides.Override) bool {
	want := ""
	if o != nil {
		want = o.Checksum
	}
	cfg, err := ini.LoadSources(ini.LoadOptions{IgnoreInlineComment: true}, path)
	if err != nil {
		return false
	}
	return cfg.Section("Desktop Entry").Key(desktopOverrideChecksumKey).String() == want
}

// Apply after appimaged has generated Exec, desktop actions and metadata,
// but before serializing the final desktop entry.
func applyDesktopOverride(cfg *ini.File, o *desktopoverrides.Override) error {
	if o == nil {
		return nil
	}
	entry := cfg.Section("Desktop Entry")
	exec, err := desktopoverrides.ComposeExec(entry.Key("Exec").Value(), o.Environment, o.AppendArguments)
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(o.DesktopValues))
	for key := range o.DesktopValues {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		entry.Key(key).SetValue(o.DesktopValues[key])
	}
	entry.Key("Exec").SetValue(exec)
	entry.Key(desktopOverrideChecksumKey).SetValue(o.Checksum)
	return nil
}
