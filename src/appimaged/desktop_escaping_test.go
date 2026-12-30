package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/probonopd/go-appimage/internal/desktopoverrides"
	"gopkg.in/ini.v1"
)

// Check the bytes actually written to disk, including go-ini quoting.
func TestDesktopOverrideEscaping(t *testing.T) {
	old := ini.PrettyFormat
	t.Cleanup(func() { ini.PrettyFormat = old })
	ini.PrettyFormat = false

	for _, tc := range []struct{ value, encoded string }{
		{"xcb", "xcb"},
		{`$HOME`, `\\$HOME`},
		{`a"b`, `a\\"b`},
		{`C:\temp`, `C:\\\\temp`},
		{`a\\b`, `a\\\\\\\\b`},
		{"a`b", "a\\\\`b"},
		{"a#b;c", "a#b;c"},
		{"%U", "%%U"},
	} {
		cfg := ini.Empty()
		entry := cfg.Section("Desktop Entry")
		entry.Key("Exec").SetValue(`"/appimaged" wrap "/Demo.AppImage" %U`)
		o := &desktopoverrides.Override{
			Environment: map[string]string{"CHECK": tc.value},
			Checksum:    "test",
		}
		if err := applyDesktopOverride(cfg, o); err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		if _, err := cfg.WriteTo(&buf); err != nil {
			t.Fatal(err)
		}
		got := string(fixDesktopFile(buf.Bytes()))
		want := `Exec=env "CHECK=` + tc.encoded + `" "/appimaged" wrap "/Demo.AppImage" %U`
		if !strings.Contains(got, "\n"+want+"\n") {
			t.Errorf("value %q: wanted %q in %q", tc.value, want, got)
		}
	}
}

func TestFixDesktopFilePreservesPlainValues(t *testing.T) {
	input := []byte("[Desktop Entry]\nName=Demo\nExec=demo %U\n")
	if got := fixDesktopFile(input); !bytes.Equal(got, input) {
		t.Errorf("plain desktop entry changed: %q", got)
	}
}
