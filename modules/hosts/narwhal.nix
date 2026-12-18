{ inputs, config, ... }:
let
  m = config.flake.modules;
in
{
  configurations.nixos.narwhal.module = { config, pkgs, ... }: {
    imports = [
      m.nixos.base
      m.nixos.ssh-server
      m.nixos.sops
      m.nixos.docker
      m.nixos.tailscale
      m.nixos.rex
      m.nixos.adguardhome
      m.nixos.homepage
      m.nixos.scrutiny
      m.nixos.gatus
      m.nixos.immich
      m.nixos.glances
      m.nixos.auto-upgrade
      m.nixos.ntfy-client
      m.nixos.eriz
      m.nixos.hyprland
      m.nixos.sunshine
      m.nixos.vnc
      m.nixos.hp-printer
      m.nixos.nvidia
      m.nixos.caddy
      m.nixos.nas
      m.nixos.vpn-server
      inputs.disko.nixosModules.disko
      ./_hardware/x86_64-narwhal.nix
      ./_hardware/x86_64-narwhal-disko.nix
    ];

    home-manager.users.eric.imports = [ m.homeManager.hyprland ];

    nixpkgs.hostPlatform = "x86_64-linux";

    networking.hostName = "narwhal";

    vpnServer.natPmp443 = true;

    # the fios ip is dynamic, and the vpn clients reach narwhal through the router's port forwards by this name
    # the default dns-only record matters, since cloudflare's proxy carries neither reality nor hysteria2
    services.cloudflare-dyndns = {
      enable = true;
      apiTokenFile = config.sops.secrets."api/cloudflare".path;
      domains = [ "home.eriz.cc" ];
    };

    # ntfy runs on turtle at its own domain; link out, no local caddy vhost
    homepageTiles = [
      {
        name = "ntfy";
        group = "Infrastructure";
        href = "https://${config.ntfyHost}";
        proxy = false;
        description = "Push notifications";
        icon = "ntfy.svg";
      }
    ];

    # wake-on-lan on the wired NIC
    networking.interfaces.enp5s0.wakeOnLan.enable = true;

    # wifi on the same subnet as enp5s0 gave tailscale a second, slower lan path (73 ms vs 3 ms)
    # that it kept switching to, under time machine's smb mount
    networking.networkmanager.unmanaged = [ "wlo1" ];

    # persistent machine-check, memory, pcie error log
    hardware.rasdaemon.enable = true;

    # a runaway job in an ssh or rex session hits this cap instead of exhausting the host
    # the desktop runs under user@.service, outside these scopes
    # no swap, since zram uses ram the cap does not count
    systemd.units."session-.scope" = {
      overrideStrategy = "asDropin";
      text = ''
        [Scope]
        MemoryMax=8G
        MemorySwapMax=0
      '';
    };

    # cyberpower CP850PFCLCD on usb, shuts narwhal down on low battery
    # upsd listens on localhost only, so the password can sit in the store
    power.ups = {
      enable = true;
      mode = "standalone";
      ups.cyberpower = {
        driver = "usbhid-ups";
        port = "auto";
      };
      users.upsmon = {
        passwordFile = "${pkgs.writeText "upsmon-password" "local-only"}";
        upsmon = "primary";
      };
      upsmon.monitor.cyberpower.user = "upsmon";
    };

    # dont sleep
    systemd.sleep.settings.Sleep = {
      AllowSuspend = "no";
    };

    # autologin into hyprland at boot so agents have a live desktop to drive
    services.greetd.settings.initial_session = {
      command = "uwsm start hyprland-uwsm.desktop";
      user = "eric";
    };

    fileSystems."/mnt/external" = {
      device = "/dev/disk/by-uuid/a4e08c36-c690-4d1d-a8dc-7b207e1d3418";
      fsType = "ext4";
      options = [
        "nofail"
        "noatime"
        "x-systemd.device-timeout=10s"
      ];
    };
    # root-owned, since tmpfiles refuses an owner change below a dir owned by a regular user
    systemd.tmpfiles.rules = [ "d /mnt/external 0755 root root -" ];

    boot = {
      loader = {
        systemd-boot = {
          enable = true;
          configurationLimit = 10;
          consoleMode = "max";
        };
        efi.canTouchEfiVariables = true;
      };
    };

    # narwhal has no working public IPv6, so prefer IPv4 addresses
    environment.etc."gai.conf".text = ''
      precedence ::ffff:0:0/96  100
    '';

    environment.systemPackages = [ pkgs.perf ];
  };
}
