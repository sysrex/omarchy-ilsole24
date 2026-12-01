# Sole Reader for Omarchy

Browse Il Sole 24 Ore headlines from your Omarchy bar. Click the newspaper icon and a front page of the ten newest headlines drops down under it. Click a story, or use the arrow keys and Enter, to open it in your browser.

Sole Reader reads public RSS feeds and keeps a small local cache of headlines. Your browser opens the article on the publisher’s site, where subscriber articles use your own sign-in. Sole Reader is an independent project.

## Install

You’ll need **Omarchy 4 (Quattro)** and a Chromium-based browser supported by Omarchy’s web-app launcher.

1. Download and unpack the Linux archive for your machine. Choose `amd64` for x86-64 or `arm64` for ARM64. SHA-256 checksums are available alongside the archives. [Latest release](https://github.com/sysrex/omarchy-ilsole24/releases/latest)
2. From the unpacked directory, install the CLI and add the widget.

   ```sh
   mkdir -p "$HOME/.local/bin"
   install -m 755 ./sole-reader "$HOME/.local/bin/sole-reader"
   omarchy plugin add https://github.com/sysrex/omarchy-ilsole24.git --enable
   ```

3. Click the **newspaper icon** on the right side of the Omarchy bar. For subscriber articles, sign into the publisher’s site in the same browser profile Omarchy uses. [Il Sole 24 Ore](https://www.ilsole24ore.com)

<details>
<summary>Build from source</summary>

With Go 1.22 or later, run these commands from a checkout. Then add the widget using the command above.

```sh
mkdir -p "$HOME/.local/bin"
go build -o "$HOME/.local/bin/sole-reader" .
```

</details>

## Reading headlines

The default feeds are **Homepage, Italia, Economia, Finanza, and Norme e Tributi**. The picker shows the latest distinct headlines with their feed, publication time, and a short RSS excerpt. Press Esc to close it.

| Command | What it does |
| --- | --- |
| `sole-reader json` | Refreshes if due and prints the ten newest headlines as JSON. The bar panel uses this. |
| `sole-reader open URL` | Opens an Il Sole 24 Ore article URL in your browser. |
| `sole-reader` | Opens the picker. Uses Omarchy’s selector, Walker, or the terminal, in that order. |
| `sole-reader terminal` | Opens the numbered terminal picker directly. |
| `sole-reader refresh` | Refreshes feeds that are due without opening the picker. |
| `sole-reader waybar` | Prints the cached headline count and latest headline for Waybar. |

By default, each feed is refreshed at most every 30 minutes. If a refresh fails, Sole Reader keeps the previous headlines and waits longer before trying again. Omarchy opens selected articles in browser app mode, which may create a new window for each article.

## Preferences

The defaults work without a config file. To customize them, create `$XDG_CONFIG_HOME/sole-reader/config.json`, or `~/.config/sole-reader/config.json` if `XDG_CONFIG_HOME` is unset.

```json
{
  "feeds": ["primapagina", "italia", "economia", "finanza", "norme-e-tributi"],
  "refresh_minutes": 30,
  "notify_homepage": false,
  "launcher_name": "Sole Reader",
  "browser_profile": "",
  "browser_data_dir": ""
}
```

- **Feeds.** You can also select `mondo`, `tecnologia`, `finanza-personale`, `management`, `cultura`, `salute`, `viaggi`, `food`, `moda`, `motori`, `casa`, `sport24`, `commenti`, and `radiocor`. The `primapagina` ID reads the publisher’s `homepage.xml` feed. Set `refresh_minutes` between 30 and 1440.
- **Browser profile.** Leave both fields empty to use Omarchy’s default. For a specific profile, open `chrome://version` in the signed-in browser. Put the last component of **Profile Path**, such as `Profile 1`, in `browser_profile`. Set `browser_data_dir` to an absolute path only if you use a custom browser data directory.
- **Notifications.** Set `notify_homepage` to `true` and keep `primapagina` in the feed list. After the first successful refresh, newly seen homepage headlines can trigger a desktop notification. Omarchy’s notification helper can open the latest article when clicked. The `notify-send` fallback displays the alert.

<details>
<summary>Homepage launcher and keyboard shortcut</summary>

To add a separate homepage launcher, pass a generic icon to Omarchy’s installer. Substitute another local generic PNG if the example path is unavailable.

```sh
omarchy-webapp-install "Sole Reader" "https://www.ilsole24ore.com" \
  /usr/share/icons/HighContrast/256x256/mimetypes/text-x-generic.png
```

On older installers that accept icons by filename, copy the PNG to `~/.local/share/applications/icons/sole-reader-generic.png` and pass `sole-reader-generic.png` as the third argument.

Open **Sole Reader** from the Omarchy app launcher with Super+Space. If you use a custom browser profile, add the corresponding `--profile-directory` or `--user-data-dir` flags to the `Exec=` line in `~/.local/share/applications/Sole Reader.desktop`.

To bind the picker to a free shortcut, add an entry to `~/.config/hypr/bindings.lua`.

```lua
o.bind("SUPER + CTRL + F8", "Sole Reader headlines", "sole-reader")
```

On older Hyprland setups, use `bind = SUPER CTRL, F8, exec, sole-reader` in `bindings.conf`.

</details>

<details>
<summary>Background refresh and Waybar</summary>

For notifications or a fresh Waybar count while the picker is closed, add these files in `~/.config/systemd/user/`. Adjust `ExecStart` if you installed the binary elsewhere.

**`sole-reader.service`**

```ini
[Unit]
Description=Refresh Sole Reader RSS cache

[Service]
Type=oneshot
Environment=PATH=%h/.local/share/omarchy/bin:/usr/share/omarchy/bin:/usr/local/bin:/usr/bin
ExecStart=%h/.local/bin/sole-reader refresh
```

**`sole-reader.timer`**

```ini
[Unit]
Description=Check whether Sole Reader RSS is due for refresh

[Timer]
OnStartupSec=1min
OnUnitActiveSec=5min

[Install]
WantedBy=timers.target
```

```sh
systemctl --user daemon-reload
systemctl --user enable --now sole-reader.timer
systemctl --user start sole-reader.service
```

The timer checks whether a refresh is due every five minutes. For Waybar, put `custom/sole-reader` in a module list and add this entry to your configuration.

```jsonc
"custom/sole-reader": {
  "exec": "sole-reader waybar",
  "return-type": "json",
  "interval": 60,
  "on-click": "sole-reader",
  "escape": false
}
```

Use the full path to the CLI if Waybar cannot find it in its environment.

</details>

## Uninstall

1. Run `omarchy plugin remove io.github.sysrex.sole-reader` to remove the bar widget.
2. If you set up background refresh, run `systemctl --user disable --now sole-reader.timer`, remove the two user unit files, and run `systemctl --user daemon-reload`.
3. Remove the CLI from its installation directory and any shortcuts or Waybar entries you added. Run `omarchy-webapp-remove "Sole Reader"` if you installed the separate homepage launcher.
4. To clear preferences and cached headlines, remove the `sole-reader` subdirectories under your XDG config and cache directories, usually `~/.config` and `~/.cache`.

## Development

```sh
go test ./...
go vet ./...
omarchy plugin validate .
```

Sole Reader is available under the [MIT License](LICENSE).
