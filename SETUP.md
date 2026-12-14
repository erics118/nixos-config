# Setup

There are two paths:

- macOS: follow this page from [Install Nix](#install-nix) down to [Post setup](#post-setup)
- NixOS desktop or cloud VM, new or reinstalled: jump to
  [Install with nixos-anywhere](#install-with-nixos-anywhere). It builds the host from another
  machine, ships its keys and the repo, and ends at [Post setup](#post-setup)

## Install Nix

macOS only. Use the official installer from nixos.org, not Determinate Nix, which breaks
nix-darwin activation.

Enable flakes and nix-command for the bootstrap shell. Don't edit `/etc/nix/nix.conf`. The first
switch enables both.

```sh
export NIX_CONFIG='experimental-features = nix-command flakes'
```

## GitHub SSH Access

```sh
ssh-keygen -t ed25519 -f ~/.ssh/id_ed25519 -C "eric@HOSTNAME"
ssh-keygen -t ed25519 -f ~/.ssh/id_ed25519_github_erics118 -C "eric@HOSTNAME"
```

Add `id_ed25519_github_erics118` to GitHub at <https://github.com/settings/keys> twice, as an
Authentication key and as a Signing key. `modules/eric/git.nix` signs every commit with it.

Make git clone with that key:

```sh
export GIT_SSH_COMMAND="ssh -i ~/.ssh/id_ed25519_github_erics118 -o IdentitiesOnly=yes"
```

## Clone the repository

The clone gets what is on GitHub, so push the new host's files and `flake.lock` first.

```sh
git clone git@github.com:erics118/nixos-config ~/nixos-config
git clone git@github.com:erics118/nixos-config-private ~/nixos-config-private
```

Both checkouts must live at exactly these paths. A NixOS host gets both from
[5. Ship the repo](#5-ship-the-repo).

## Define the host

macOS only. NixOS hosts are defined in [Install with nixos-anywhere](#install-with-nixos-anywhere).

Create `modules/hosts/HOSTNAME.nix`. Make sure to `git add`.

```nix
{ config, ... }:
let
  m = config.flake.modules;
in
{
  configurations.darwin.HOSTNAME.module = {
    imports = [
      m.darwin.base
      m.darwin.sops # from nixos-config-private
    ];
    nixpkgs.hostPlatform = "aarch64-darwin";

    networking.hostName = "HOSTNAME";

    home-manager.users.eric.imports = [ m.homeManager.darwin ];
  };
}
```

## Set up sops

Each host has two keys in the private repo's `.sops.yaml`:

- `host_HOSTNAME`: the host's age key, used to decrypt on activation
- `eric_HOSTNAME`: your SSH key, used to edit secrets from that machine

On a new macOS device, derive the host's age key. A NixOS host gets both keys in
[3. Make the keys](#3-make-the-keys).

```sh
nix run nixpkgs#ssh-to-age -- < /etc/ssh/ssh_host_ed25519_key.pub
```

On an existing machine, in the private repo:

- Add `&host_HOSTNAME age1...` with the age key that you just derived
- Add `&eric_HOSTNAME ssh-ed25519 ...` with the contents of `~/.ssh/id_ed25519.pub`
- Reference the anchors in `key_groups`
- On a reinstall, replace the host's existing `host_HOSTNAME` and `eric_HOSTNAME` keys instead
  of adding new ones
- Run `sops updatekeys secrets/secrets.yaml`
- Commit and push:
  `git add .sops.yaml secrets/secrets.yaml && git commit -m "add keys for HOSTNAME" && git push`

On a new macOS device, bump the private pinned input and build:

```sh
nix flake update nixos-config-private
# first build. `just switch` works after that
sudo nix run nix-darwin -- switch --flake .#HOSTNAME
```

A NixOS host bumps the lock in [4. Register the keys](#4-register-the-keys), before
nixos-anywhere builds it.

---

## Install with nixos-anywhere

[nixos-anywhere](https://github.com/nix-community/nixos-anywhere) installs NixOS on an existing
cloud VM, or on a desktop booted from the installer. Run every step from an existing nix machine
unless it says otherwise.

Reinstalling narwhal? Read [Reinstalling narwhal](#reinstalling-narwhal) first.

### 1. Boot the target

For a desktop, boot the minimal x86_64 ISO from <https://nixos.org/download> (pick the UEFI boot
entry) and unplug any disk you want to keep. Then, on its console:

```sh
sudo -i
nmtui # wifi only
mkdir -p ~/.ssh && curl -L https://github.com/erics118.keys > ~/.ssh/authorized_keys
systemctl start sshd # the installer doesn't start it
ip -4 addr
```

Use `root@<that address>` as `USERNAME@HOST` and `id_ed25519_github_erics118` as `KEY` below.

### 2. Define the host

Reinstall: the host files exist. Check that the disko `device` still names the target's disk
(`ls -l /dev/disk/by-id/` on the target), and go to step 3.

New host: for a desktop disk, set the disko `device` to its `/dev/disk/by-id/` path. A desktop
with a GPU driver and a few kernels wants a `1G` ESP, as
`modules/hosts/_hardware/x86_64-narwhal-disko.nix` has.

<details>
<summary>

Add the disko layout to `modules/hosts/_hardware/ARCH-HOSTNAME-disko.nix`. Use `lsblk` to confirm.

</summary>

```nix
{
  disko.devices.disk.main = {
    device = "/dev/sda";
    type = "disk";
    content = {
      type = "gpt";
      partitions = {
        ESP = {
          type = "EF00";
          size = "512M";
          content = {
            type = "filesystem";
            format = "vfat";
            mountpoint = "/boot";
            mountOptions = [ "umask=0077" ];
          };
        };
        root = {
          size = "100%";
          content = {
            type = "filesystem";
            format = "ext4";
            mountpoint = "/";
          };
        };
      };
    };
  };
}
```

</details>

<details>
<summary>

Add the host module to `modules/hosts/HOSTNAME.nix`.

</summary>

```nix
{ inputs, config, ... }:
let
  m = config.flake.modules;
in
{
  configurations.nixos.HOSTNAME.module = {
    imports = [
      m.nixos.base
      m.nixos.ssh-server
      m.nixos.sops # from nixos-config-private
      m.nixos.tailscale
      inputs.disko.nixosModules.disko
      ./_hardware/ARCH-HOSTNAME.nix
      ./_hardware/ARCH-HOSTNAME-disko.nix
    ];
    nixpkgs.hostPlatform = "ARCH";

    networking.hostName = "HOSTNAME";

    boot.loader.systemd-boot.enable = true;
    boot.loader.efi.canTouchEfiVariables = true;
  };
}
```

</details>

Add a stub containing `{ }` at `modules/hosts/_hardware/ARCH-HOSTNAME.nix`.

`git add` all three files.

### 3. Make the keys

Make every key the host needs on this machine, in a temp dir laid out like the target's `/`.
nixos-anywhere copies it onto the new system in step 6.

```sh
HOSTNAME=...
extra=$(mktemp -d) # outside the repo, so no private key can be committed
install -d -m 755 "$extra/etc/ssh" "$extra/home"
install -d -m 700 "$extra/home/eric" "$extra/home/eric/.ssh" "$extra/root" "$extra/root/.ssh"
ssh-keygen -q -t ed25519 -N '' -C "root@$HOSTNAME" -f "$extra/etc/ssh/ssh_host_ed25519_key"
ssh-keygen -q -t ed25519 -N '' -C "eric@$HOSTNAME" -f "$extra/home/eric/.ssh/id_ed25519"
ssh-keygen -q -t ed25519 -N '' -C "eric@$HOSTNAME" -f "$extra/home/eric/.ssh/id_ed25519_github_erics118"
ssh-keygen -q -t ed25519 -N '' -C "root@$HOSTNAME-deploy" -f "$extra/root/.ssh/id_deploy"
```

Keep this shell open. Steps 4 to 6 use `$extra` and `$HOSTNAME`.

### 4. Register the keys

sops, in the private repo
([nixos-config-private](https://github.com/erics118/nixos-config-private)). Commit or stash any
other edit to `secrets/secrets.yaml` first, since the commit below takes the whole file.

- `host_HOSTNAME` is `nix run nixpkgs#ssh-to-age -- < "$extra/etc/ssh/ssh_host_ed25519_key.pub"`
- `eric_HOSTNAME` is the contents of `"$extra/home/eric/.ssh/id_ed25519.pub"`
- Reinstall: replace the values of the existing `&host_HOSTNAME` and `&eric_HOSTNAME` anchors
- New host: add both anchors under `keys`, and `*host_HOSTNAME` and `*eric_HOSTNAME` under
  `key_groups`

```sh
sops updatekeys secrets/secrets.yaml
git commit -m "keys for $HOSTNAME" -- .sops.yaml secrets/secrets.yaml
git push
```

Lock, in this repo. Install from a clean checkout whose HEAD is pushed.

```sh
nix flake update nixos-config-private
git add flake.lock modules/hosts/$HOSTNAME.nix modules/hosts/_hardware/*-$HOSTNAME*.nix
git commit -m "keys for $HOSTNAME"
git push
```

GitHub:

- <https://github.com/settings/keys>: add
  `"$extra/home/eric/.ssh/id_ed25519_github_erics118.pub"` twice, as an Authentication key and as
  a Signing key. Reinstall: delete the old host's two keys
- Hosts importing `m.nixos.auto-upgrade` only:
  <https://github.com/erics118/nixos-config-private/settings/keys>: add
  `"$extra/root/.ssh/id_deploy.pub"` as a read-only deploy key titled `HOSTNAME`. Reinstall:
  delete the old one

### 5. Ship the repo

Clone after the pushes:

```sh
git clone git@github.com:erics118/nixos-config "$extra/home/eric/nixos-config"
git clone git@github.com:erics118/nixos-config-private "$extra/home/eric/nixos-config-private"
```

### 6. Install

`KEY` is the existing SSH key for the target machine.

```sh
nix run github:nix-community/nixos-anywhere -- \
  --generate-hardware-config nixos-generate-config ./modules/hosts/_hardware/ARCH-$HOSTNAME.nix \
  --flake .#$HOSTNAME \
  --build-on remote \
  --extra-files "$extra" \
  --chown /home/eric 1000:100 \
  --target-host USERNAME@HOST \
  -i ~/.ssh/KEY --ssh-option IdentitiesOnly=yes
```

`HOST` is the target's address (IP or DNS), not the nix hostname. Then:

```sh
rm -rf "$extra" # the keys now live on the host
ssh-keygen -R HOST # the host key changed, so refresh every name you reach it by
ssh-keygen -R "$HOSTNAME.dolphin-sailfin.ts.net"
git status --short modules/hosts/_hardware/
```

If the generated hardware file changed, commit and push it.

### 7. First boot

- eric's console password is the plaintext behind the `eric/password` hash in sops.
- A host that autologins into a desktop, like narwhal, still offers a console on Ctrl+Alt+F2.
- On wifi, connect with `nmtui`.

Continue with [Post setup](#post-setup).

---

## Post setup

- `gh`: run `gh auth login`
- `claude`, `codex`, and `pi`: install each with its own installer, not nix
- AdGuard Home: set clients and other UI settings by hand
- Tailscale:
  - Run `sudo tailscale up --advertise-exit-node` once and authenticate.
  - Approve the exit node in the admin console.
  - On a reinstall, delete the old machine in the admin console first, or the new one registers
    as `HOSTNAME-1`.
  - On narwhal, point these at the new tailnet IP (`tailscale ip -4`): the Cloudflare `h` and
    `*.h` A records for `h.eriz.cc`, and the admin console's DNS nameserver.
- A host that adds `m.nixos.auto-upgrade` after install needs a deploy key. Make one with
  `sudo ssh-keygen -t ed25519 -N '' -C root@HOSTNAME-deploy -f /root/.ssh/id_deploy` and add its
  `.pub` as a read-only deploy key on nixos-config-private.

## Reinstalling narwhal

Its data lives on the USB disk at `/mnt/external` and survives a reinstall. Unplug it for the
install.

Mounting the disk starts the services that need it. So after the first boot, block Immich before
plugging the disk back in:

```sh
sudo mkdir -p /run/systemd/system.control
sudo ln -s /dev/null /run/systemd/system.control/immich-server.service
sudo systemctl daemon-reload
```

Then:

- Immich: while `immich-server` has never started, restore the newest dump in
  `/mnt/external/immich/backups`, per <https://docs.immich.app/administration/backup-and-restore>.
  Then unblock it:

  ```sh
  sudo rm /run/systemd/system.control/immich-server.service
  sudo systemctl daemon-reload
  sudo systemctl start immich-server
  ```

- Time Machine: on the Mac, remove the narwhal disk, delete its keychain entries, and add it back
  as `smb://eric@narwhal.dolphin-sailfin.ts.net/timemachine` with the `samba/eric` password from
  sops
- Time Machine restores skip two sets of folders. Rebuild them (`npm install`, `cargo build`,
  `direnv reload`):
  - the fixed paths in
    `sudo defaults read /Library/Preferences/com.apple.TimeMachine SkipPaths`
  - any folder listed by `mdfind "com_apple_backup_excludeItem = 'com.apple.backupd'"`
