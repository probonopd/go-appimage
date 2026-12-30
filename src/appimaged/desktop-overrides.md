# Persistent desktop entry overrides

appimaged regenerates launchers in `$XDG_DATA_HOME/applications`. To keep
personal settings across regenerations, create a UTF-8 file ending in
`.conf` in `$XDG_CONFIG_HOME/appimaged/overrides.d/`. The default directory
is `~/.config/appimaged/overrides.d/`.

For example, save this as `editor.conf` and adapt the filename pattern and
options to your application.

```ini
[Match]
PathGlob=~/Applications/ExampleEditor-*.AppImage

[Desktop Entry]
Comment=My text editor
Categories=Utility;TextEditor;

[Environment]
QT_QPA_PLATFORM=xcb

[Launch]
AppendArguments=--profile "Work files"
```

Restart appimaged to apply changes immediately. Otherwise, changes take
effect the next time appimaged integrates the AppImage. The configuration
directory is not watched. To restore the original settings, remove the
override file and restart appimaged.

## Matching

Use exactly one criterion in `[Match]`. The most specific match wins.

1. `Path` matches the exact AppImage path.
2. `UpdateInformation` matches the full update information string embedded
   in an AppImage.
3. `PathGlob` uses Go's `filepath.Match` on the full path. The example
   matches successive versioned filenames in the same directory.

Both path criteria support `~/`. If multiple files tie at the highest
priority, appimaged logs the conflict and applies none of them.

## Settings

* `[Desktop Entry]` changes unlocalized keys in the main entry. Key names
  can contain ASCII letters, digits and hyphens. appimaged reserves
  `Exec`, `TryExec`, `Actions`, `X-ExecLocation` and all `X-AppImage-*` keys.
  Overrides leave Desktop Actions unchanged.
* `[Environment]` sets literal values via `env`. User assignments follow
  any original assignments and take precedence. Values are written to the
  generated launcher in plain text. Keep credentials out of these files.
* `[Launch]` accepts `AppendArguments` in Desktop Entry `Exec` syntax.
  Double-quote arguments containing spaces. appimaged appends this fragment
  after the original arguments, including any field codes such as `%U`.

Blank lines and lines beginning with `#` or `;` are ignored. Semicolons
within values are preserved. Files must be regular files of at most 1 MiB.
Symbolic links to regular files are supported. Invalid overrides are logged
and skipped.

The generated `X-AppImage-Override-Checksum` tracks the selected file.
Changing or removing it invalidates the launcher on the next integration
even if the launcher is newer than the AppImage.
