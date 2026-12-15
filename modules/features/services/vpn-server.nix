{
  # censorship-resistant vpn for phones in china: vless+reality over tcp (xray) and hysteria2 over udp (sing-box)
  # xray serves reality because it probes the target's maxUselessRecords (xray 26.3.27), sing-box's uTLS does not
  # the phone profile and the notes are in the private repo's vpn/ folder
  flake.modules.nixos.vpn-server =
    {
      config,
      lib,
      pkgs,
      ...
    }:
    let
      cfg = config.vpnServer;
      ph = config.sops.placeholder;
      secret = name: config.sops.secrets."vpn/${name}".path;
    in
    {
      options.vpnServer = {
        port = lib.mkOption {
          type = lib.types.port;
          default = 8443;
          description = "Port xray listens on over tcp and sing-box listens on over udp";
        };
        hopPorts = lib.mkOption {
          type = lib.types.str;
          default = "20000:29999";
          description = "Udp range redirected to the hysteria2 port, for client port hopping. Must miss tailscale's 41641 and mosh's 60000-61000";
        };
        redirect443 = lib.mkOption {
          type = lib.types.bool;
          default = false;
          description = "Redirect tcp and udp 443 arriving off the tailnet to the vpn port, on a host with no router to map 443";
        };
        natPmp443 = lib.mkOption {
          type = lib.types.bool;
          default = false;
          description = "Keep the router forwarding tcp and udp 443 to the vpn port over nat-pmp, on a host behind one";
        };
        realityTarget = lib.mkOption {
          type = lib.types.str;
          default = "addons.mozilla.org";
          description = "Site reality impersonates: tls 1.3, h2, no redirect, reachable from china (ooni: 582 of 631 ok, 2025-12 to 2026-12), and not on xray's discouraged list";
        };
      };

      config = {
        sops.secrets =
          lib.genAttrs
            [
              "vpn/uuid"
              "vpn/reality-private-key"
              "vpn/reality-short-id"
              "vpn/hy2-password"
              "vpn/hy2-obfs"
              "vpn/hy2-cert"
              "vpn/hy2-key"
            ]
            (_: {
              restartUnits = [ "sing-box.service" ];
            });

        # the module writes settings to the store, so the config goes through a root-only template
        # the .json suffix picks xray's parser
        sops.templates."xray.json" = {
          restartUnits = [ "xray.service" ];
          content = builtins.toJSON {
            log.loglevel = "warning";
            inbounds = [
              {
                listen = "0.0.0.0";
                inherit (cfg) port;
                protocol = "vless";
                settings = {
                  clients = [
                    {
                      id = ph."vpn/uuid";
                      flow = "xtls-rprx-vision";
                    }
                  ];
                  decryption = "none";
                };
                streamSettings = {
                  network = "raw";
                  security = "reality";
                  # cubic, the kernel default, crawls when the long path from china loses packets
                  sockopt.tcpCongestion = "bbr";
                  realitySettings = {
                    target = "${cfg.realityTarget}:443";
                    serverNames = [ cfg.realityTarget ];
                    privateKey = ph."vpn/reality-private-key";
                    shortIds = [ ph."vpn/reality-short-id" ];
                  };
                };
              }
            ];
            # freedom blocks private ranges for vless by default, so the tailnet needs an allow
            # tailscaled routes 100.64.0.0/10 for every process, so freedom reaches tailnet devices
            outbounds = [
              {
                protocol = "freedom";
                settings.finalRules = [
                  {
                    action = "allow";
                    ip = [ "100.64.0.0/10" ];
                  }
                ];
              }
            ];
          };
        };

        services.xray = {
          enable = true;
          settingsFile = config.sops.templates."xray.json".path;
        };

        services.sing-box = {
          enable = true;
          settings = {
            log.level = "warn";
            inbounds = [
              {
                type = "hysteria2";
                listen = "0.0.0.0";
                listen_port = cfg.port;
                obfs = {
                  type = "salamander";
                  password._secret = secret "hy2-obfs";
                };
                users = [ { password._secret = secret "hy2-password"; } ];
                # self-signed, and the client pins its public key
                tls = {
                  enabled = true;
                  alpn = [ "h3" ];
                  certificate._secret = secret "hy2-cert";
                  key._secret = secret "hy2-key";
                };
              }
            ];
            outbounds = [ { type = "direct"; } ];
          };
        };

        # each forward is an hour's lease, and a router reboot drops it
        # only the timer starts this, so a dead router can't fail a switch and roll it back
        systemd.services.vpn-port-forward = lib.mkIf cfg.natPmp443 {
          description = "forward port 443 on the router to the vpn port";
          startAt = "*:0/5";
          path = [ pkgs.libnatpmp ];
          serviceConfig = {
            Type = "oneshot";
            DynamicUser = true;
          };
          # the router may grant another port when 443 is taken, so check which one it mapped
          script = ''
            for proto in tcp udp; do
              natpmpc -a 443 ${toString cfg.port} $proto 3600 | grep -F "Mapped public port 443 "
            done
          '';
        };

        networking.firewall = {
          allowedTCPPorts = [ cfg.port ];
          allowedUDPPorts = [ cfg.port ];
          # the redirect happens in nat prerouting, so the filter only sees cfg.port
          # tailscale0 is skipped, so tailnet services on 443 stay reachable
          # forwarded traffic (docker, the mullvad namespace) is skipped, so their outbound 443 stays theirs
          extraCommands = ''
            iptables -t nat -N vpn-redirect 2>/dev/null || true
            iptables -t nat -F vpn-redirect
            iptables -t nat -C PREROUTING -j vpn-redirect 2>/dev/null || iptables -t nat -A PREROUTING -j vpn-redirect
            iptables -t nat -A vpn-redirect -i tailscale0 -j RETURN
            iptables -t nat -A vpn-redirect -m addrtype ! --dst-type LOCAL -j RETURN
            iptables -t nat -A vpn-redirect -p udp --dport ${cfg.hopPorts} -j REDIRECT --to-ports ${toString cfg.port}
          ''
          + lib.optionalString cfg.redirect443 ''
            iptables -t nat -A vpn-redirect -p tcp --dport 443 -j REDIRECT --to-ports ${toString cfg.port}
            iptables -t nat -A vpn-redirect -p udp --dport 443 -j REDIRECT --to-ports ${toString cfg.port}
          '';
          extraStopCommands = ''
            iptables -t nat -D PREROUTING -j vpn-redirect 2>/dev/null || true
            iptables -t nat -F vpn-redirect 2>/dev/null || true
            iptables -t nat -X vpn-redirect 2>/dev/null || true
          '';
        };
      };
    };
}
