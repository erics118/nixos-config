# Sketchybar

The items are listed in `items/init.lua`. Runtime errors, Lua ones included, go to
`/tmp/sketchybar_eric.err.log`.

## Dependencies

- The bar does not start without the Lua module from nixpkgs `sbarlua`, linked by
  `sketchybar.nix`.
- sketchybar is built from the fork in `modules/overlays/sketchybar.nix`.
- The tailscale item needs `/Applications/Tailscale.app` for its icons.
- `battery.lua` and `sleep.lua` run `sudo pmset`. That works only for the exact commands allowed
  NOPASSWD in `modules/features/base/darwin.nix`.

## Helpers

`sketchybar.nix` builds the C helpers in `event_providers`, `menus`, and `symbol_image`. After
editing their sources, run `just switch`.

## Wifi

`helpers/wifi/wifi.m` reads the Wi-Fi network name and signal for `items/wifi.lua`. macOS shows
the network name only to an app with Location Services access, so `wifi.m` runs inside
`/Applications/SketchybarWifi.app`, which `just switch` builds and installs.

Run `sketchybar-wifi authorize` once and click Allow. Rebuilds keep the grant.
