---
id: install
icon: file.download
group: start
title: Install Aego
order: 0
---
# Install Aego

Install the desktop editor and the `aego` command line tool for your operating system. You can create and run Aego Script projects without installing Go.

## Download

Choose a package from the [latest release](https://git.akarpov.ru/sanspie/aego/releases/latest). To check a download, compare its SHA-256 digest with the entry for that filename in `SHA256SUMS.txt`.

- **Windows** — run the installer. Open Aego from the Start menu or double-click a `.aego` project. To use `aego` in a terminal, select **Add aego to my PATH** during the first installation or pass `/S /ADDPATH` to setup. This affects only your user account. Updates preserve your choice.
- **macOS** — choose Apple Silicon or Intel to match your Mac. Open the disk image and drag Aego into Applications, or extract the app from the ZIP. The app is not notarized.
- **Linux** — on x86-64, make the AppImage executable and launch it. For a command line installation, use the tarball or the script below.

## Command line

On Linux x86-64, this installs the latest stable release under `~/.local`.

```sh
curl -fsSL https://aego.akarpov.ru/install.sh | sh
```

On Windows, run the following command in PowerShell to install for the current user. Use the graphical installer if you want to add `aego` to your PATH during setup.

```powershell
irm https://aego.akarpov.ru/install.ps1 | iex
```

Both scripts check the archive against `SHA256SUMS.txt`. If the selected release is unavailable, they stop. To choose another build on Linux, replace the final `sh` with `sh -s -- --version TAG` or `sh -s -- --nightly`. On Windows, set `$env:AEGO_CHANNEL` to the release tag or `"nightly"` before running the command. Use the full tag including its initial `v`.

## Updates

Open **Help → Check for Updates** to check the selected channel. The update settings control when Aego downloads a new version.

- **Download and install on restart** downloads in the background. Follow progress in the Task Center. Choose **Restart to Update** after saving your work. **Later** keeps the offer available. **Skip This Version** dismisses the offer until a newer version is available.
- **Ask before downloading** waits for your approval. **Only when I check** disables automatic checks.
- **Help → Nightly Updates** switches to preview builds. You can also select the channel in the launcher.
- The updater verifies the signature on the release manifest and checks the downloaded file against its hash. Windows and Linux packages do not have a trusted publisher signature.
- Use **Help → Restore Previous Version** to return to the saved build.
- In a terminal, inspect the current version with `aego update status`. Use `aego update check`, `aego update apply` and `aego update restore` to check, update and roll back.

On Linux, `install.sh` places each build in its own directory under `share/aego`. The `current` and `previous` links select the active build and the rollback copy. A reinstall uses a fresh directory when the version is already present. The updater leaves other directories in place.

Double-click an AppImage to launch the editor. To use its bundled CLI without installing it, run `./Aego.AppImage --cli version` or `./Aego.AppImage --cli update status`, substituting the name of the file you downloaded.

On Windows, the installer replaces the program files after the editor closes. Shortcuts and file associations are preserved. If setup is interrupted, close any running copies of Aego and run the installer again. Keep the previous installer for a manual rollback.

On macOS, the updater replaces the application bundle. For a source build or distribution package, update through your build tools or package manager.

## From source

Install Go 1.27, a C compiler, CMake and Ninja. The first build downloads SDL 3 and compiles it in `.cache/native`.

On Debian and Ubuntu, install the native build dependencies with the following command.

```sh
sudo apt-get install -y build-essential cmake ninja-build pkg-config \
  libgl1-mesa-dev libegl1-mesa-dev libgles2-mesa-dev \
  libx11-dev libxext-dev libxrandr-dev libxcursor-dev libxfixes-dev libxi-dev libxss-dev libxtst-dev libxkbcommon-dev \
  libwayland-dev wayland-protocols libdecor-0-dev \
  libasound2-dev libpulse-dev libdrm-dev libgbm-dev libudev-dev libdbus-1-dev libibus-1.0-dev
```

On macOS, `xcode-select --install`, then `brew install go cmake ninja`. On Windows, use the UCRT64 shell of [MSYS2](https://www.msys2.org/): `pacman -S mingw-w64-ucrt-x86_64-gcc mingw-w64-ucrt-x86_64-cmake mingw-w64-ucrt-x86_64-ninja`.

```sh
git clone https://git.akarpov.ru/sanspie/aego.git
cd aego
make bootstrap && make cli
```

Run `.cache/bin/aego edit` to open the project launcher. Run `.cache/bin/aego version` to check the version of this build.

## Requirements

The desktop renderer needs OpenGL 3.3. Check your OS, CPU architecture and graphics driver before installing. Virtual machines and remote desktops can restrict graphics access.

The online demo and Try it prefer WebGL 2. If the browser blocks it, they switch to **Canvas 2D** automatically. Sprites, tiles, input and the Inspector still work. Lights are simplified. Meshes, 3D, shadows and shader effects need WebGL 2. To see them, enable browser graphics acceleration and restart the browser. If both rendering modes are blocked, download the project and open it in the desktop editor.

## Native Go extensions

Projects with native Go code need Go on the development machine. Keep the Go toolchain available when editing or building those projects.

[Create your first project →](ref:quickstart)
