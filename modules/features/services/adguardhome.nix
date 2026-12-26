{
  flake.modules.nixos.adguardhome =
    _:
    let
      port = 3000;
    in
    {
      services.adguardhome = {
        enable = true;

        # mutable so the UI can manage clients and stats
        # settings below are merged over the on-disk file on every start
        # so filters stay nix-owned and UI edits to them are lost
        mutableSettings = true;

        settings = {
          dns = {
            # no IPv6, as the router narwhal uses doesn't support it
            # the first answer wins, so quad9's blocking 9.9.9.9 would block a site only sometimes
            upstream_mode = "parallel";
            upstream_dns = [
              "https://1.1.1.1/dns-query"
              "https://9.9.9.10/dns-query"
            ];
            # plain dns, for when https itself fails
            fallback_dns = [
              "1.1.1.1"
              "9.9.9.10"
            ];
          };

          # declaring filters here makes Nix own the blocklist set
          filters = [
            {
              enabled = true;
              id = 1;
              name = "AdGuard DNS filter";
              url = "https://adguardteam.github.io/HostlistsRegistry/assets/filter_1.txt";
            }
            {
              enabled = true;
              id = 2;
              name = "AdAway Default Blocklist";
              url = "https://adguardteam.github.io/HostlistsRegistry/assets/filter_2.txt";
            }
            {
              enabled = true;
              id = 5;
              name = "OISD Blocklist Small";
              url = "https://adguardteam.github.io/HostlistsRegistry/assets/filter_5.txt";
            }
            {
              enabled = true;
              id = 11;
              name = "Malicious URL Blocklist (URLHaus)";
              url = "https://adguardteam.github.io/HostlistsRegistry/assets/filter_11.txt";
            }
            {
              enabled = true;
              id = 30;
              name = "Phishing URL Blocklist (PhishTank and OpenPhish)";
              url = "https://adguardteam.github.io/HostlistsRegistry/assets/filter_30.txt";
            }
          ];
        };
      };

      networking.firewall = {
        allowedTCPPorts = [
          53
          port
        ];
        allowedUDPPorts = [ 53 ];
      };

      homepageTiles = [
        {
          name = "AdGuard Home";
          group = "Infrastructure";
          inherit port;
          subdomain = "adguard";
          description = "DNS & ad blocking";
          icon = "adguard-home.svg";
          widget = {
            type = "adguard";
            username = "{{HOMEPAGE_VAR_ADGUARD_USERNAME}}";
            password = "{{HOMEPAGE_VAR_ADGUARD_PASSWORD}}";
          };
        }
      ];
    };
}
