# Sole Reader for Omarchy

Sole Reader is a personal, keyboard-first reader for Il Sole 24 Ore and has no official affiliation with the publisher. The Go CLI reads public RSS metadata. Your Omarchy web app opens the live site in your Chromium-based browser, where you sign in with your own subscription to read subscriber articles. The CLI performs no article requests, scraping, or login automation.

On Omarchy 4, you can install the [native bar widget](#optional-omarchy-4-bar-widget) for one-click access to the headline picker.

## v0 · Install the web app

1. Open `https://www.ilsole24ore.com` in the regular browser and profile that Omarchy uses for web apps. Sign in there first. Omarchy chooses a supported Chromium-based default browser or falls back to its configured Chromium-based browser. Check your local `omarchy-launch-webapp` if you use a different default browser.
2. From a terminal, install the launcher with an explicit generic PNG. The example uses a local icon from HighContrast. Substitute another local generic icon if that file is absent.

   ```sh
   omarchy-webapp-install "Sole Reader" "https://www.ilsole24ore.com" \
     /usr/share/icons/HighContrast/256x256/mimetypes/text-x-generic.png
   ```

   On older installers that only resolve local icons by name, first copy the generic PNG to `~/.local/share/applications/icons/sole-reader-generic.png` and pass `sole-reader-generic.png` as the third argument.
3. Open **Sole Reader** from the application launcher with Super+Space. Check that the app opens in its own window and that a subscriber article is readable in that session.

If you use a nondefault profile, open `chrome://version` in your signed-in browser window. The last component of **Profile Path** is the directory name, such as `Profile 1`. Add the corresponding flags to the web app's `Exec=` line in `~/.local/share/applications/Sole Reader.desktop` and to the picker config below. Include `--user-data-dir` only if the signed-in browser uses a custom data directory. For example:

```ini
Exec=omarchy-launch-webapp "https://www.ilsole24ore.com" "--profile-directory=Profile 1" "--user-data-dir=/home/you/Browser Data"
```

The stock launcher passes the selected URL to the browser in app mode. The browser may open another app window for each URL. The existing session is shared when the browser and profile match.

[Omarchy web apps manual](https://omarchy.org/manual/web-apps/)

## v1 · Pick an article

Build with Go 1.22+ on Linux and put the binary on your session's `PATH`. For example:

```sh
mkdir -p "$HOME/.local/bin"
go build -o "$HOME/.local/bin/sole-reader" .
sole-reader
```

Sole Reader prefers `omarchy-menu-select`, then Walker in dmenu mode if installed, then a numbered terminal list. Use `sole-reader terminal` to open the terminal list directly. Search or choose a row with the keyboard. The picker shows the recent headline, feed, local publication time when available, and a short excerpt from the feed description. The newest 80 distinct headlines appear first. Selecting one passes its URL to `omarchy-launch-webapp`.

The five default feeds are Homepage, Italia, Economia, Finanza, and Norme e Tributi. Each is refreshed on demand at most every 30 minutes by default. A failed feed keeps its last successful headlines and backs off for 60, 120, then 240 minutes at the default interval. The cache stays under `$XDG_CACHE_HOME/sole-reader/headlines.json` (usually `~/.cache/sole-reader/headlines.json`) and holds up to 64 items per feed. HTTP requests use the fixed HTTPS RSS endpoints and reject redirects. Foreground use needs no timer.

### Optional keybindings

On Omarchy installs with Lua bindings, add entries like these to `~/.config/hypr/bindings.lua` using free shortcuts. When you use explicit browser profile flags, put the same flags in the homepage command or use your installed desktop entry.

```lua
o.bind("SUPER + CTRL + F8", "Sole Reader headlines", "sole-reader")
o.bind("SUPER + CTRL + F9", "Sole Reader homepage", "omarchy-launch-webapp https://www.ilsole24ore.com")
```

On older Hyprland installs, use the matching form in `bindings.conf`, such as `bind = SUPER CTRL, F8, exec, sole-reader`. For a session with neither graphical picker, bind your terminal emulator to run `sole-reader terminal`.

## v2 · Config, notifications, and Waybar

Create `$XDG_CONFIG_HOME/sole-reader/config.json` (usually `~/.config/sole-reader/config.json`) only when you want to override defaults. Set `notify_homepage` to `true` to opt in. Empty profile values use the same browser defaults as the stock web app.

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

`launcher_name` sets the picker prompt and notification app label. Use the same label when installing the v0 launcher. Refresh intervals can be 30–1440 minutes. The additional supported feed IDs are `mondo`, `tecnologia`, `finanza-personale`, `management`, `cultura`, `salute`, `viaggi`, `food`, `moda`, `motori`, `casa`, `sport24`, `commenti`, and `radiocor`. Notifications require `primapagina` in the list. That ID fetches the publisher's `homepage.xml` feed directly.

After the first successful homepage refresh establishes a baseline, one notification summarizes newly seen homepage headlines per refresh. The current Omarchy notification helper lets you click through to the newest of those articles. On installs with only `notify-send`, the notification displays the headline and you can open it from the picker.

### Optional background refresh

Use `sole-reader refresh` to populate the cache without opening the picker. If you want notifications or an updated Waybar count while the picker is closed, add these user units under `~/.config/systemd/user/`. Adjust `ExecStart` if you installed the binary elsewhere.

`sole-reader.service`

```ini
[Unit]
Description=Refresh Sole Reader RSS cache

[Service]
Type=oneshot
Environment=PATH=%h/.local/share/omarchy/bin:/usr/share/omarchy/bin:/usr/local/bin:/usr/bin
ExecStart=%h/.local/bin/sole-reader refresh
```

`sole-reader.timer`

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

The timer checks freshness every five minutes. The same interval and failure backoff apply to the timer, foreground picker, and manual refresh. Review results with `journalctl --user -u sole-reader.service`.

### Optional Waybar module

On installs running Waybar, add `"custom/sole-reader"` to one of your module lists and add this object to the Waybar config. Use the full binary path for `exec` and `on-click` if Waybar's environment needs it. Reload Waybar after editing.

```json
"custom/sole-reader": {
  "exec": "sole-reader waybar",
  "return-type": "json",
  "interval": 60,
  "on-click": "sole-reader",
  "escape": false
}
```

The module shows the number of distinct cached headlines in the configured feeds, with the latest title in its tooltip. Clicking opens the picker. The status command only reads the cache, so use the timer if the count should stay fresh while the picker is closed.

### Optional Omarchy 4 bar widget

The widget requires Omarchy 4 (Quattro), the `sole-reader` CLI, and a Chromium-based browser supported by `omarchy-launch-webapp`. Build the CLI with Go 1.22 or later as described above, or unpack the archive for your architecture from the [GitHub release](https://github.com/sysrex/omarchy-ilsole24/releases/latest) and install its binary.

```sh
mkdir -p "$HOME/.local/bin"
install -m 755 ./sole-reader "$HOME/.local/bin/sole-reader"
omarchy plugin add https://github.com/sysrex/omarchy-ilsole24.git --enable
```

If you built the CLI directly into `~/.local/bin`, run only the `omarchy plugin add` command. Omarchy prompts for confirmation before installing the plugin. The widget runs only when clicked and uses the CLI's public RSS and browser launcher paths.

Click the newspaper icon on the right side of the bar to open the existing headline picker. The widget checks the desktop session's `PATH` and falls back to `~/.local/bin`. If it cannot find `sole-reader`, it shows an Omarchy desktop notification.

### Uninstall

Run `omarchy plugin remove io.github.sysrex.sole-reader` to remove the widget. If you created the optional background timer, run `systemctl --user disable --now sole-reader.timer` before deleting the two user unit files, then run `systemctl --user daemon-reload`.

Remove the CLI from its installation directory and remove any shortcuts or Waybar entries you added. If you installed the separate web launcher, run `omarchy-webapp-remove "Sole Reader"`. You can also delete the `sole-reader` subdirectories in your XDG cache and config directories to remove cached headlines and preferences.

## Checks

```sh
go test ./...
go vet ./...
go build -o /tmp/sole-reader .
```

The tests cover the RSS request boundary, redirects, metadata parsing, backoff, homepage detection, and selection validation with a stub launcher. For a desktop smoke test, run `sole-reader refresh`, check the output of `sole-reader waybar`, then run `sole-reader` and select one headline. Check that it opens in the signed-in web-app profile. Press Escape on a second run to check cancellation.

## License

Sole Reader source code and documentation are available under the [MIT License](LICENSE).
