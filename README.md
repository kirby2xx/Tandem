# Tandem

One home screen for the Steam and Epic games on a Windows PC, plus any other game or app you add. Works with a mouse, keyboard or controller.

**[Download the latest version](https://github.com/kirby2xx/Tandem/releases/latest)**: get `Tandem-Setup.exe` and run it. Tandem checks here for new versions and can update itself from its Updates button.

Tandem reads the game lists Steam and Epic keep on your PC, and starts games through those launchers. It doesn't need your Steam or Epic login. Settings and artwork stay in `%LOCALAPPDATA%\Tandem`.

## Building

Needs Go 1.26 or newer. Every library is in `vendor/`, including a slightly changed copy of go-webview2 (dark window while loading).

    set GOOS=windows
    go build -trimpath -ldflags "-s -w -H windowsgui" -o Tandem.exe .
    makensis -DOUT=Tandem-Setup.exe setup.nsi

- `steam.go`, `epic.go`, `custom.go`: finding games
- `main.go`: the app itself
- `host_windows.go`: the window and everything specific to Windows
- `update.go`: self-update, from this repository's releases only
- `ui/`: the interface

For a new version, change it in `main.go`, `setup.nsi` and the version resource, then publish a release tagged `vX.Y.Z` with `Tandem.exe` and `Tandem-Setup.exe` attached.
