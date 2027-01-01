# Tandem

One home screen for the Steam, Epic, Xbox, Riot and Ubisoft games on a Windows PC, plus any other game or app you add. Works with a mouse, keyboard or controller.

**[Download Tandem-Setup.exe](https://github.com/kirby2xx/Tandem/raw/main/download/Tandem-Setup.exe)** and run it. Windows may warn that the publisher is unknown: choose More info, then Run anyway. Tandem checks here for new versions and can update itself from its Updates button.

Tandem reads the game lists Steam and Epic keep on your PC, and starts games through those launchers. It doesn't need your Steam or Epic login. Settings and artwork stay in `%LOCALAPPDATA%\Tandem`.

Each game has a Mods page that searches GameBanana, Thunderstore and Nexus Mods. Nexus may ask for your own personal key, which is encrypted on your PC and only sent to Nexus.

**Best settings** checks your graphics card, processor and screen, shows what it would change, and changes it when you choose Apply. It can do that for BeamNG.drive, Assetto Corsa, Fortnite, Rocket League and Rainbow Six Siege (screen settings only). Other games get advice to set by hand. Your old settings are kept, with a button to put them back.

Settings has four themes: PS5, PS4, PS3 and Xbox styles. Each has its own background music, written for Tandem, or you can play a file of your own. Tandem is not made by or connected with Sony or Microsoft.

## Building

Needs Go 1.26 or newer. Every library is in `vendor/`, including a slightly changed copy of go-webview2 (dark window while loading).

    set GOOS=windows
    go build -trimpath -ldflags "-s -w -H windowsgui" -o Tandem.exe .
    makensis -DOUT=Tandem-Setup.exe setup.nsi

- `steam.go`, `epic.go`, `custom.go`: finding games
- `stores.go`: Xbox, Riot and Ubisoft, and borrowing cover art from Steam's store by exact name
- `folders.go`: folders and pictures the player chooses
- `mods.go`: the mod sites. `thunderstore.json` matches Steam games to Thunderstore, from Thunderstore's public game list
- `tune.go`: best settings for each game
- `main.go`: the app itself
- `host_windows.go`: the window and everything specific to Windows
- `update.go`: self-update, from this repository's `download` folder only
- `ui/`: the interface

For a new version, change the number in `main.go`, `setup.nsi` and the version resource, then run `sh publish.sh` and push. It builds both programs into `download/` and writes `latest.json`, which is what installed copies check.
