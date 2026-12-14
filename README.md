# nixos-config

NixOS and nix-darwin configuration for my computers

Secrets and host-specific settings live in [nixos-config-private](https://github.com/erics118/nixos-config-private)

## Hosts

- `orca` - macbook (apple silicon)
- `narwhal` - desktop pc (with nvidia gpu)
- `turtle` - cloud vm (aarch64)

Instructions for setup: [SETUP.md](./SETUP.md)

## Commands

Run `just` to list every recipe

- `just switch`: build the system and activate it
- `just build`: build without activating
- `just check`: run `nix flake check`
- `just gc`: run the garbage collector
- `just dev`: switch against the local `../nixos-config-private` checkout instead of the pinned one

## Layout

Every file under `modules/` loads automatically following the ([dendritic pattern](https://github.com/mightyiam/dendritic)). Each host file in `modules/hosts/`
picks the modules it uses
