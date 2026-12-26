# World Saver

Backs up and restores Minecraft Java and Bedrock worlds on Windows 10 and 11.

![World Saver title screen](<docs/World Saver home.png>)

![Choosing which worlds to back up](<docs/World Saver world list.png>)

## Start World Saver

Choose either option:

- **Run from the `worldsaver` folder:** Download and extract the `worldsaver` folder, install Go 1.26 or newer, open a terminal in that folder, and run `go run .`. This starts the app directly from the downloaded source.
- **Run `Install World Saver.cmd`:** Download the setup script and double-click it. It downloads the Go compiler, builds World Saver from the source bundled in the script, and installs it for your Windows account. It needs an internet connection and about 1 GB of temporary free space; administrator rights are not needed.

The app isn't code-signed, so Windows may show a blue "Windows protected your PC" box: choose **More info**, then **Run anyway**.

## Use it

1. **Back Up Worlds**: tick the worlds you want, or back up all of them.
2. **Automatic Backups**: turn on a schedule. This also installs the app for your Windows account (no administrator rights needed) and creates a task named "World Saver Backup" in Windows Task Scheduler.
3. **Restore Worlds**: tick the worlds you want, or restore all of them. The newest backup of each world is used; choose the button next to a world to pick an older one. If some worlds are already on the PC, you can keep both, skip them or replace them. A replaced world is backed up first; if it is too damaged for that (no `level.dat`), its folder is kept next to the restored world with "(old)" added to the name.

## Move to a new PC

1. In **Settings**, choose **Copy App to Backup Folder**. Copy that folder to the new PC or a USB drive.
2. On the new PC, install Minecraft, open it once and sign in.
3. Run `World Saver.exe`, choose **Restore Worlds**, then **Choose Backup Folder**, then **Restore All**.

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
