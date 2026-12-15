{ config, ... }:
let
  m = config.flake.modules;
in
{
  perSystem = { lib, pkgs, ... }: {
    # the service modules don't depend on the arch, so only the x86 runner boots them
    checks = lib.optionalAttrs (pkgs.stdenv.hostPlatform.isLinux && pkgs.stdenv.hostPlatform.isx86_64) {
      test-ntfy = pkgs.testers.runNixOSTest {
        name = "ntfy";
        nodes.machine = {
          imports = [ m.nixos.ntfy ];
          # stub for an option from nixos.base, which is too heavy to import
          options.ntfyHost = lib.mkOption { default = "ntfy.test"; };
          # the vm has no sops key, so a stub stands in for sops-nix
          options.sops = lib.mkOption { type = lib.types.anything; };
          config = {
            sops.secrets."ntfy/auth-env".path = "/dev/null";
            services.ntfy-sh.environmentFile = lib.mkForce null;
            environment.systemPackages = [ pkgs.curl ];
          };
        };
        # an anonymous publish must stay forbidden, since the server is public
        testScript = ''
          machine.wait_for_unit("ntfy-sh.service")
          machine.wait_for_open_port(2586, "::1")
          machine.succeed("curl -sf 'http://[::1]:2586/v1/health' | grep -q '\"healthy\":true'")
          code = machine.succeed("curl -s -o /dev/null -w '%{http_code}' -d hi 'http://[::1]:2586/test'")
          assert code == "403", f"anonymous publish returned {code}"
        '';
      };

      # a client reaches a server-local page through both protocols, by way of the 443 and hop-port redirects
      # test-only keys, unrelated to the real ones in sops
      test-vpn-server =
        let
          uuid = "4ee3f17f-f2d7-4187-a458-d3c9c49b98af";
          shortId = "0123456789abcdef";
          hy2 = {
            password = "test-password";
            obfs = "test-obfs";
          };
          certs = pkgs.runCommand "vpn-test-certs" { nativeBuildInputs = [ pkgs.openssl ]; } ''
            mkdir $out
            openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 3650 \
              -subj /CN=target.test -addext subjectAltName=DNS:target.test \
              -keyout $out/key.pem -out $out/cert.pem
          '';
          proxy = tag: port: outbound: {
            inbound = {
              inherit tag;
              type = "mixed";
              listen = "127.0.0.1";
              listen_port = port;
            };
            outbound = outbound // {
              tag = "out-${tag}";
              server = "server";
            };
          };
          proxies = [
            (proxy "reality" 1081 {
              type = "vless";
              server_port = 443;
              inherit uuid;
              flow = "xtls-rprx-vision";
              tls = {
                enabled = true;
                server_name = "target.test";
                utls = {
                  enabled = true;
                  fingerprint = "chrome";
                };
                reality = {
                  enabled = true;
                  public_key = "U64T4ewGijh3v1C8stac7PZpyqAbiI7COJOyLOilySw";
                  short_id = shortId;
                };
              };
            })
            (proxy "hy2" 1082 {
              type = "hysteria2";
              server_port = 25000;
              inherit (hy2) password;
              obfs = {
                type = "salamander";
                password = hy2.obfs;
              };
              tls = {
                enabled = true;
                server_name = "target.test";
                alpn = [ "h3" ];
                insecure = true;
              };
            })
          ];
        in
        pkgs.testers.runNixOSTest {
          name = "vpn-server";
          nodes.server = { config, ... }: {
            imports = [ m.nixos.vpn-server ];
            # the vm has no sops key, so a stub stands in for sops-nix
            options.sops = lib.mkOption { type = lib.types.anything; };
            config = {
              sops.placeholder = {
                "vpn/uuid" = uuid;
                "vpn/reality-private-key" = "4CY6IPcO3fvEzEUpHiQFANE2npfq7RFVan0Yb-QyhUM";
                "vpn/reality-short-id" = shortId;
              };
              sops.secrets = {
                "vpn/hy2-password".path = pkgs.writeText "hy2-password" hy2.password;
                "vpn/hy2-obfs".path = pkgs.writeText "hy2-obfs" hy2.obfs;
                "vpn/hy2-cert".path = "${certs}/cert.pem";
                "vpn/hy2-key".path = "${certs}/key.pem";
              };
              # the module reads the path, and the override supplies the rendered content
              sops.templates."xray.json".path = "/dev/null";
              services.xray.settingsFile = lib.mkForce (
                pkgs.writeText "xray.json" config.sops.templates."xray.json".content
              );
              vpnServer = {
                redirect443 = true;
                realityTarget = "target.test";
              };
              # xray probes its target at start
              systemd.services.xray.after = [ "nginx.service" ];

              # the reality target, and a page on a tailnet-range address that only the proxies can reach
              # the firewall keeps port 80 closed to the client, and lo is trusted
              networking.hosts."127.0.0.1" = [ "target.test" ];
              networking.interfaces.lo.ipv4.addresses = [
                {
                  address = "100.100.1.1";
                  prefixLength = 32;
                }
              ];
              services.nginx = {
                enable = true;
                virtualHosts."target.test" = {
                  onlySSL = true;
                  listen = [
                    {
                      addr = "127.0.0.1";
                      port = 443;
                      ssl = true;
                    }
                  ];
                  sslCertificate = "${certs}/cert.pem";
                  sslCertificateKey = "${certs}/key.pem";
                  locations."/".return = "200 target-site";
                };
                virtualHosts.backend = {
                  # wildcard bind, so nginx doesn't wait on the lo address
                  listen = [
                    {
                      addr = "0.0.0.0";
                      port = 80;
                    }
                  ];
                  locations."/".return = "200 through-vpn";
                };
              };
            };
          };
          nodes.client = {
            services.sing-box = {
              enable = true;
              settings = {
                inbounds = map (p: p.inbound) proxies;
                outbounds = map (p: p.outbound) proxies;
                route.rules = map (p: {
                  inbound = p.inbound.tag;
                  outbound = p.outbound.tag;
                }) proxies;
              };
            };
            environment.systemPackages = [ pkgs.curl ];
          };
          testScript = ''
            start_all()
            server.wait_for_unit("xray.service")
            server.wait_for_unit("sing-box.service")
            server.wait_for_open_port(8443)
            client.wait_for_unit("sing-box.service")
            client.wait_for_open_port(1082)

            client.fail("curl -sf --max-time 5 http://server/")
            for port in (1081, 1082):
                client.succeed(f"curl -sf --max-time 30 -x socks5h://127.0.0.1:{port} http://100.100.1.1/ | grep -q through-vpn")

            # a probe without the reality key gets the target site
            # ipv4 only, like the 443 redirect
            client.succeed("curl -4 -sfk --max-time 10 --connect-to target.test:443:server:443 https://target.test/ | grep -q target-site")
          '';
        };
    };
  };
}
