# Firefox

Chrome customization for Firefox Developer Edition, tested on 158.

- macOS: the app in `/Applications`, not from nix
- Linux: the nixpkgs build from `programs.firefox`

## How it loads

- `firefox.nix` links `chrome/` and `user.js` into the profile, so edits are live. The profile is
  `gcl3mics.dev-edition-default` on macOS and
  `~/.config/mozilla/firefox/ob0g1466.dev-edition-default` on Linux.
- `firefox.nix` links each top-level entry under `chrome/` by name. A new entry needs its own line
  there.
- `.uc.js` scripts in `chrome/JS/` run through
  [fx-autoconfig](https://github.com/MrOtherGuy/fx-autoconfig). On macOS, a Firefox update wipes
  it from the app bundle, and the next switch restores it.

## After an edit

- `.uc.js` scripts: restart with the startup cache cleared. Use the button in `about:support`, or
  Tools > userScripts > Clear startup cache & Restart Firefox Developer Edition
- `userChrome.css`, `userContent.css`: restart Firefox

## Extension dependencies

- `sidebar-launcher-footer.uc.js` needs the Sidebery fork (add-on id `sidebery-fork@erics118`).
- `userChrome.css` reads colors set by Adaptive Tab Bar Colour (ATBC).
- `userContent.css` themes about: pages with Catppuccin Mocha in dark mode. ATBC can't read
  about: pages and paints their toolbar with built-in colors. An ATBC rule `about:*` set to
  `#1e1e2e` makes the toolbar match.
