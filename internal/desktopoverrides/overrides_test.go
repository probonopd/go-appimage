package desktopoverrides

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestReadAndResolve(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "glob.conf", `[Match]
PathGlob=/home/user/Applications/Plexamp-*.AppImage
[Desktop Entry]
Name=Plexamp
Categories=AudioVideo;Audio;Player;
[Environment]
QT_QPA_PLATFORM=xcb
[Launch]
AppendArguments=--profile "two words"
`)
	img := Image{Path: "/home/user/Applications/Plexamp-3.8.AppImage"}
	o, err := Resolve(dir, img)
	if err != nil || o == nil {
		t.Fatalf("expected glob override, got %v, %v", o, err)
	}
	if o.DesktopValues["Categories"] != "AudioVideo;Audio;Player;" || o.Environment["QT_QPA_PLATFORM"] != "xcb" {
		t.Fatalf("values corrupted: %+v", o)
	}
	original := o.Checksum
	writeFile(t, dir, "glob.conf", strings.ReplaceAll(string(mustRead(t, filepath.Join(dir, "glob.conf"))), "Plexamp\n", "Plexamp Player\n"))
	o, err = Resolve(dir, img)
	if err != nil || o == nil || o.Checksum == original {
		t.Fatalf("changed content must change checksum: %+v, %v", o, err)
	}
	img.Path = "/home/user/Applications/Plexamp-3.9.AppImage"
	o, err = Resolve(dir, img)
	if err != nil || o == nil {
		t.Fatalf("versioned filename should still match: %v", err)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMatchPriority(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "glob.conf", "[Match]\nPathGlob=/apps/Plexamp-*.AppImage\n")
	writeFile(t, dir, "update.conf", "[Match]\nUpdateInformation=gh-releases-zsync|publisher|plexamp\n")
	writeFile(t, dir, "exact.conf", "[Match]\nPath=/apps/Plexamp-4.AppImage\n")
	o, err := Resolve(dir, Image{Path: "/apps/Plexamp-4.AppImage", UpdateInformation: "gh-releases-zsync|publisher|plexamp"})
	if err != nil || o == nil || filepath.Base(o.Filename) != "exact.conf" {
		t.Fatalf("wrong priority: %+v, %v", o, err)
	}
	if err := os.Remove(filepath.Join(dir, "exact.conf")); err != nil {
		t.Fatal(err)
	}
	o, err = Resolve(dir, Image{Path: "/apps/Plexamp-4.AppImage", UpdateInformation: "gh-releases-zsync|publisher|plexamp"})
	if err != nil || o == nil || filepath.Base(o.Filename) != "update.conf" {
		t.Fatalf("expected update information: %+v, %v", o, err)
	}
}

func TestAmbiguousMatchingAndHigherPriority(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "g1.conf", "[Match]\nPathGlob=/apps/*.AppImage\n")
	writeFile(t, dir, "g2.conf", "[Match]\nPathGlob=/apps/Foo*.AppImage\n")
	o, err := Resolve(dir, Image{Path: "/apps/Foo.AppImage"})
	if o != nil || err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("expected conflict, got %+v %v", o, err)
	}
	writeFile(t, dir, "exact.conf", "[Match]\nPath=/apps/Foo.AppImage\n")
	o, err = Resolve(dir, Image{Path: "/apps/Foo.AppImage"})
	if err != nil || o == nil || filepath.Base(o.Filename) != "exact.conf" {
		t.Fatalf("higher priority should resolve conflict: %+v %v", o, err)
	}
}

func TestInvalidFilesNotBlockingValidOverrides(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "bad.conf", "[Desktop Entry]\nExec=not-allowed\n")
	writeFile(t, dir, "good.conf", "[Match]\nPath=/apps/Test.AppImage\n")
	o, err := Resolve(dir, Image{Path: "/apps/Test.AppImage"})
	if o == nil || err == nil {
		t.Fatalf("valid selected but invalid reported: %+v %v", o, err)
	}
}

func TestRejectReservedKeysAndInvalidSyntax(t *testing.T) {
	cases := []string{
		"[Match]\nPath=/apps/a\n[Desktop Entry]\nExec=evil\n",
		"[Match]\nPath=/apps/a\n[Desktop Entry]\nX-ExecLocation=/elsewhere\n",
		"[Match]\nPath=/apps/a\n[Desktop Entry]\nActions=Trash\n",
		"[Match]\nPathGlob=[broken\n",
		"[Match]\nPath=/apps/a\nPathGlob=/apps/*\n",
		"[Match]\nPath=/apps/a\n[Environment]\nINVALID-NAME=value\n",
		"[Match]\nPath=/apps/a\n[Launch]\nAppendArguments=\"unterminated\n",
	}
	for _, content := range cases {
		dir := t.TempDir()
		path := filepath.Join(dir, "invalid.conf")
		writeFile(t, dir, "invalid.conf", content)
		if _, err := Read(path); err == nil {
			t.Errorf("expected error for %q", content)
		}
	}
}

func TestComposeExec(t *testing.T) {
	base := `env EXISTING=old MODE=prod "/path with spaces/appimaged" wrap "/apps/Test.AppImage" %F`
	result, err := ComposeExec(base, map[string]string{"EXISTING": "new", "VALUE": "a b%$\\c"}, `--flag "two words"`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(result, `env EXISTING=old MODE=prod "EXISTING=new" "VALUE=a b%%\\$\\\\c" "/path with spaces/appimaged"`) {
		t.Fatalf("injection in wrong position or escaping wrong: %q", result)
	}
	if !strings.HasSuffix(result, `%F --flag "two words"`) {
		t.Fatalf("missing arguments: %q", result)
	}
	noEnv, err := ComposeExec(`"/path/appimaged" wrap "/apps/Test.AppImage"`, map[string]string{"LD_PRELOAD": "/lib/a.so"}, "")
	if err != nil || !strings.HasPrefix(noEnv, `env "LD_PRELOAD=/lib/a.so" `) {
		t.Fatalf("missing env prefix: %q %v", noEnv, err)
	}
}

func TestComposeExecAssignmentWithoutEnv(t *testing.T) {
	got, err := ComposeExec(`EXISTING=from-app "/appimaged" wrap "/apps/Test.AppImage"`,
		map[string]string{"EXISTING": "from-user"}, "")
	if err != nil || !strings.HasPrefix(got, `env EXISTING=from-app "EXISTING=from-user" "/appimaged"`) {
		t.Fatalf("user assignment must take precedence: %q %v", got, err)
	}
}

func TestMissingDirectory(t *testing.T) {
	o, err := Resolve(filepath.Join(t.TempDir(), "missing"), Image{Path: "/apps/Test.AppImage"})
	if o != nil || err != nil {
		t.Fatalf("missing directory is normal: %+v, %v", o, err)
	}
}

func TestReadSizeLimit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "limit.conf")
	const header = "[Match]\nPath=/apps/Demo.AppImage\n#"
	atLimit := header + strings.Repeat("x", maxOverrideSize-len(header))
	writeFile(t, dir, "limit.conf", atLimit)
	if _, err := Read(path); err != nil {
		t.Fatalf("exactly 1 MiB should be accepted: %v", err)
	}
	writeFile(t, dir, "limit.conf", atLimit+"x")
	if _, err := Read(path); err == nil || !strings.Contains(err.Error(), "1 MiB") {
		t.Fatalf("expected size error, got %v", err)
	}
}

func TestResolveSkipsFIFOAndFollowsRegularSymlink(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "a.conf"), 0600); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "settings", "[Match]\nPath=/apps/Demo.AppImage\n[Desktop Entry]\nX-Demo-1=ok\n")
	if err := os.Symlink("settings", filepath.Join(dir, "b.conf")); err != nil {
		t.Fatal(err)
	}
	o, err := Resolve(dir, Image{Path: "/apps/Demo.AppImage"})
	if err == nil || !strings.Contains(err.Error(), "a.conf") {
		t.Fatalf("expected FIFO warning, got %v", err)
	}
	if o == nil || o.DesktopValues["X-Demo-1"] != "ok" {
		t.Fatalf("expected valid symlinked override, got %+v", o)
	}
}

func TestRejectInvalidDesktopEntries(t *testing.T) {
	dir := t.TempDir()
	const header = "[Match]\r\nPath=/apps/Demo.AppImage\r\n[Desktop Entry]\r\n"
	for _, line := range []string{
		"Bad Key=yes", "Bad_Key=yes", "X-Demo:Key=yes", "Name=bad\x00value",
		"Name=bad\rvalue", "Name=bad\xff", "X-AppImage-Override-Checksum=fake",
	} {
		writeFile(t, dir, "bad.conf", header+line+"\r\n")
		if _, err := Read(filepath.Join(dir, "bad.conf")); err == nil {
			t.Errorf("accepted invalid line %q", line)
		}
	}
	writeFile(t, dir, "good.conf", header+"Comment=Caffè\r\n")
	o, err := Read(filepath.Join(dir, "good.conf"))
	if err != nil || o.DesktopValues["Comment"] != "Caffè" {
		t.Fatalf("UTF-8 and CRLF should be accepted: %+v, %v", o, err)
	}
}
