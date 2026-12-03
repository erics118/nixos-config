# Sketchybar

`sketchybarrc` loads `helpers/` and then `init.lua`, which sets up the bar and the items in `items/init.lua`:

- left: apple, smhkd, menus, spaces, yabai, front_app
- right: calendar, battery, wifi, tailscale, weather, sleep, cpu

## Dependencies

- The Lua module `~/.local/share/sketchybar_lua/sketchybar.so` comes from nixpkgs `sbarlua`, linked by `sketchybar.nix`. Without it the bar does not start.
- sketchybar is built from the fork in `modules/overlays/sketchybar.nix`. `typographical_width` in `default.lua` is merged upstream (FelixKratz/SketchyBar#826) but not yet in a release, so the stock nixpkgs build lacks it.

## Helpers

- The C helpers in `event_providers`, `menus`, and `symbol_image` are built by `sketchybar.nix` and linked to `~/.local/share/sketchybar_helpers/`. After editing their sources, run `just switch`. Compile errors show in the switch output, and runtime errors, Lua ones included, go to `/tmp/sketchybar_eric.err.log`.
- `helpers/symbols.lua` caches each rendered PNG in `~/.cache/sketchybar/symbols/<build>/`, where `<build>` is the nix store directory of `symbol_image`, and renders only when the file is missing. A rebuilt helper gets a fresh cache, and the old one is removed at load.
- `battery.lua` and `sleep.lua` run `sudo pmset`. That works only for the exact commands allowed NOPASSWD in `modules/features/base/darwin.nix`.
- `wifi/` holds `wifi.m` and the `Info.plist` of `SketchybarWifi.app`, the wifi item's helper. See [Wifi](#wifi).
- `symbol_image` draws `tailscale` and `tailscale.off` from the `StatusBarIcon` and `StatusBarIconDimmed` template images in `/Applications/Tailscale.app`'s asset catalog, so the tailscale item needs the app installed.
- `app_icons.lua` loads the icon map from the `sketchybar-app-font` package, linked by `sketchybar.nix`, so names match the installed font.

## Wifi

`helpers/wifi/wifi.m` feeds the bar item in `items/wifi.lua` with Wi-Fi power, the network name, and signal.

- It runs inside `SketchybarWifi.app`, since macOS shares the network name only with an app bundle that has Location access. `sketchybar.nix` builds the app, and `signedApps` in `modules/features/base/codesign.nix` installs it at `/Applications/SketchybarWifi.app`, signed with eric-codesign.
- Run `sketchybar-wifi authorize` once and click Allow. The grant is tied to the bundle id and the certificate, so rebuilds keep it. Without it the name is empty and the helper says so on stderr, in `/tmp/sketchybar_eric.err.log`.
- The item refreshes on `wifi_change`, which the sketchybar fork's `src/wifi.m` posts when `State:/Network/Global/IPv4` changes. That covers switching networks from anywhere and Wi-Fi turning off. Signal changes show at the next `routine` update.

### Getting network names without Location Services

macOS 14.4+ hides SSIDs from processes without Location Services access.

- `ipconfig getsummary en0` prints `SSID : <redacted>`. `sudo ipconfig sethidewifiinfo 0` unhides it (stored as `HideWiFiInfo` in `/Library/Preferences/SystemConfiguration/com.apple.IPConfiguration.control.plist`). `ipconfig setverbose 1` does not.
- `networksetup -getairportnetwork en0` says "You are not associated with an AirPort network."
- `system_profiler SPAirPortDataType` has the current SSID but takes 12-24s. It lists nearby names only after `sethidewifiinfo 0`, and gives signal for the connected network only.
- CoreWLAN (`CWWiFiClient`) in a compiled binary returns `ssid nil` and `nil` scan names. Signal (`rssiValue`) and known networks (`configuration.networkProfiles`) work without permission. Ad-hoc signing a binary with an Apple-looking identifier does not help.
- Apple-signed interpreters get names. `osascript -l JavaScript` (JXA) and the Xcode `swift` interpreter both return scan names, even when launched by sketchybar.
- The private CoreWiFi framework (`/System/Library/PrivateFrameworks/CoreWiFi.framework`) through JXA gives everything with the default `HideWiFiInfo`: `CWFInterface.networkName` is the current SSID, `currentScanResult.signalStrength` its signal. Load the bundle and use `$.NSClassFromString("CWFInterface")`, since JXA does not expose it as `$.CWFInterface`.
- On macOS 27.2.1, `CWFInterface.alloc.init` leaves `interfaceName` nil and `powerOn` false. `initWithServiceType(5)` binds `en0` and gives power and signal, but `networkName` and scan names are nil: locationd now checks osascript's location authorization.
- On macOS 27.2.1, the current SSID is hidden everywhere tried: CoreWLAN `ssid`, scutil `SSID_STR`, `ipconfig getsummary` (even after `ipconfig setverbose 1`), `system_profiler`. BSSIDs are hidden too. CoreWLAN `cachedScanResults` through JXA still has names, so the old `status.js` took the cached result on the interface's channel with the nearest RSSI. That guess showed RedRover while on eduroam, since Cornell access points broadcast RedRover, eduroam, and Cornell-Visitor from one radio.
- CoreWLAN's own `scanForNetworksWithNameError` finds only 1 to 3 networks, while a `CWFInterface` scan finds about 10 and fills the CoreWLAN cache.
- CoreWiFi's `signalStrength` is `(RSSI + 90) / 60`. JXA returns CoreWLAN integers like `rssiValue` as strings.
- A helper `.app` holding Location permission gets the real name, even when a launchd job runs it, since locationd credits the bundle that contains the executable. CoreWLAN reads stay nil until the process calls `NSApplication.shared` and the authorization callback reports the grant. Both findings come from hnykda/wifi-heatmapper's helper, whose approach `wifi.m` follows.

### Signal bars

- `signalStrength` is `(RSSI + 90) / 60`. This fit all 26 results of one scan.
- The SF Symbol `wifi` takes a variable value. Arcs light above 0, from 0.338 to 0.340, and from 0.678 to 0.680. In RSSI that is 1 bar above -90, 2 at -69 and above, 3 at -49 and above.
- Pass `signalStrength` straight to the symbol so the cutoffs are Apple's own.
