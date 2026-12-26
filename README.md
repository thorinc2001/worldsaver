# World Saver

<<<<<<< HEAD
Backs up and restores Minecraft Java and Bedrock worlds on Windows 10 and 11.

## Start World Saver

Choose either option:

- **Run from the `worldsaver` folder:** Download and extract the `worldsaver` folder, install Go 1.26 or newer, open a terminal in that folder, and run `go run .`. This starts the app directly from the downloaded source.
- **Run `Install World Saver.cmd`:** Download the setup script and double-click it. It downloads the Go compiler, builds World Saver from the source bundled in the script, and installs it for your Windows account. It needs an internet connection and about 1 GB of temporary free space; administrator rights are not needed.

The app isn't code-signed, so Windows may show a blue "Windows protected your PC" box: choose **More info**, then **Run anyway**.

## Use it

1. **Back Up Worlds**: tick the worlds you want, or back up all of them.
2. **Automatic Backups**: turn on a schedule. This also installs the app for your Windows account (no administrator rights needed) and creates a task named "World Saver Backup" in Windows Task Scheduler.

## Move to a new PC

1. In **Settings**, choose **Copy App to Backup Folder**. Copy that folder to the new PC or a USB drive.
2. On the new PC, install Minecraft, open it once and sign in.
3. Run `World Saver.exe`, choose **Restore Worlds**, then **Choose Backup Folder**.

## Where worlds are found

- Bedrock: the current save folder (`%APPDATA%\Minecraft Bedrock`), the older Microsoft Store folder, Preview, and Education.
- Java: `.minecraft`, custom game folders set in the launcher, Prism, PolyMC, CurseForge, Modrinth, ATLauncher, GDLauncher, FTB and Technic.
- Anything else, such as a server folder: add it in Settings.

## What a backup is

Normal files you can open without World Saver. Java backups are `.zip` files; unzip one into `saves`. Bedrock backups are `.mcworld` files; double-click one to import it. Every backup is read back and checked before it counts as done.

- Bedrock behavior and resource packs that a world uses are included when they are installed as normal or development packs. Marketplace packs are not; Minecraft downloads those again.
- Java mods are not included. Install the same mods before opening a modded world.
- A world that is open in Minecraft is not backed up. Scheduled backups wait up to 3 hours for it to be closed.

## Build it

Needs Go 1.26 or newer. All libraries are in `third_party`.

    go test ./engine
    go build -trimpath -ldflags "-s -w -H windowsgui" -o "World Saver.exe" .

`rsrc_windows_amd64.syso` holds the icon and version details, made from `build/app.rc` with `windres`.
On Mac or Linux, `go run . /some/test/home` serves the same app in a browser for trying out changes.

## Credits

Fonts: Jersey 10 and Pixelify Sans (SIL Open Font License). Window: go-webview2 and go-winloader. Textures, landscape and icon are original.

Not an official Minecraft product. Not approved by or associated with Mojang or Microsoft.
=======
World Saver is a free Windows app that backs up and restores Minecraft worlds, for both Java and Bedrock Edition. It finds the worlds on your PC, lists them with their names and pictures, and saves one or all of them by hand or on a schedule.

![World Saver title screen](docs/home.png)

![Choosing which worlds to back up](docs/world-list.png)

## Features

- **Finds your worlds.** Scans for Java, Bedrock, Bedrock Preview, Minecraft Education and popular mod launchers.
- **Backs up one, some or all.** Each backup is read back and checked before it counts as done.
- **Runs on a schedule.** Every few hours, daily or weekly, through Windows Task Scheduler. Unchanged worlds are skipped.
- **Restores safely.** If the world already exists, keep both or replace it. Replacing backs up the current one first.
- **Moves worlds to a new PC.** Take the backup folder with you and restore from it.
- **Uses ordinary files.** Backups are `.zip` (Java) and `.mcworld` (Bedrock), so you can open them without World Saver.

## Requirements

- 64-bit Windows 10 or 11
- For the installer: an internet connection and about 1 GB of free space during setup

You don't need administrator rights.

## Install

1. Download `Install World Saver.cmd` from the [Releases page](../../releases).
2. Double-click it and wait for **Done!**
3. Open World Saver from the Start menu or desktop.

The installer has the source code inside. It downloads the official Go compiler from [go.dev](https://go.dev/dl/), verifies its checksum, builds the app on your PC, installs it for your Windows account and deletes the compiler.

The installer isn't code-signed, so Windows may show a warning. If you trust this repository, choose **More info**, then **Run anyway**. Some antivirus programs and Smart App Control may block it.

To update, close World Saver and run the newer installer. Your backups and settings stay in place. To remove the app, use **Windows Settings > Apps**. Your backups stay.

## Use

### Back up

Choose **Back Up Worlds**, tick the worlds you want, then **Back Up Selected** or **Back Up All**. Quit a world in Minecraft first; open worlds can't be backed up.

Backups go to `Documents\World Saver Backups`. In **Settings** you can pick another drive or a cloud folder, which also protects you if the PC breaks.

### Back up automatically

Choose **Automatic Backups**, turn them on, and pick how often and which worlds. If the PC is off at that time, the backup runs soon after it's back on. If you're playing, it waits up to 3 hours for you to quit the world.

World Saver keeps the newest 10 automatic backups of each world. You can change that in **Settings**. Backups you make by hand are never removed automatically.

### Restore

Choose **Restore Worlds**, pick a world, pick a backup, then **Restore This Backup**. Restart Minecraft if it was open.

### Move to a new PC

1. On the old PC, open **Settings** and choose **Copy App to Backup Folder**.
2. Copy the backup folder to a USB drive or the new PC.
3. On the new PC, install Minecraft, open it once and sign in.
4. Run `World Saver.exe` from the backup folder.
5. Choose **Restore Worlds**, then **Choose Backup Folder**.

## Where it looks

| Edition | Places searched |
| --- | --- |
| Bedrock | Current save folder (`%APPDATA%\Minecraft Bedrock`), older Microsoft Store folder, Preview, Education |
| Java | `.minecraft`, custom game folders from the launcher, Prism Launcher, PolyMC, CurseForge, Modrinth, ATLauncher, GDLauncher, FTB, Technic |

For anything else, such as a server folder, use **Settings > Add Folder**.

## What's in a backup

| Included | Not included |
| --- | --- |
| The whole world folder | Java mods; install the same ones before opening a modded world |
| Bedrock behavior and resource packs the world uses, if installed as normal or development packs | Marketplace packs; Minecraft downloads those again |

To restore without World Saver, unzip a Java backup into your `saves` folder, or double-click a `.mcworld` file to import it into Bedrock.

Java and Bedrock worlds use different formats. World Saver doesn't convert between them.

## Project status

Version 1.0.0 is new. It has been tested with sample worlds on a Windows compatibility layer (Wine), not yet widely on real PCs. Try one backup and one restore, choosing **Keep both worlds**, before you rely on it. If something goes wrong, please [open an issue](../../issues) with your Windows version, your Minecraft edition and a screenshot.

## Build from source

You need [Go](https://go.dev/dl/) 1.26 or newer. The libraries are included in `third_party`.

```powershell
go test ./engine
go build -trimpath -ldflags "-s -w -H windowsgui" -o "World Saver.exe" .
```

To make a new one-file installer after changing the code (needs Python 3):

```powershell
python installer/make.py "Install World Saver.cmd"
```

On Linux or macOS, `go run . /path/to/test/home` serves the app in a browser so you can try interface changes.

| Folder or file | Contents |
| --- | --- |
| `engine/` | Scanning, backup, restore and tests |
| `ui/` | The interface |
| `app.go`, `server.go` | Connects the interface to the engine |
| `main_windows.go`, `win_windows.go` | App window, installing, shortcuts and scheduled task |
| `installer/` | The one-file installer |
| `build/` | Icon and version details |
| `third_party/`, `licenses/` | Included libraries and font licenses |

## Privacy

World Saver has no accounts, ads or tracking, and doesn't upload your worlds. Only the installer uses the internet, to download the Go compiler.

## Credits

- Fonts: [Jersey 10](https://fonts.google.com/specimen/Jersey+10) and [Pixelify Sans](https://fonts.google.com/specimen/Pixelify+Sans), SIL Open Font License
- App window: [go-webview2](https://github.com/jchv/go-webview2) and [go-winloader](https://github.com/jchv/go-winloader)
- Windows support: [golang.org/x/sys](https://github.com/golang/sys)

The textures, landscape and icon were made for this project.

World Saver is not an official Minecraft product. It is not approved by or associated with Mojang or Microsoft.
>>>>>>> c094684b5c51f1b3b46ad1caac5ed1edadcb2a48
