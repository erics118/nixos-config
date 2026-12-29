{
  flake.modules =
    let
      client = { config, pkgs, ... }: {
        environment.systemPackages = [ pkgs.eriz ];

        # read by the eriz cli
        sops.templates."eriz-credentials" = {
          content = ''
            CF_ACCESS_CLIENT_ID='${config.sops.placeholder."eriz/client_id"}'
            CF_ACCESS_CLIENT_SECRET='${config.sops.placeholder."eriz/client_secret"}'
          '';
          owner = "eric";
          mode = "0600";
        };

        # a template path under home would make sops-nix create ~/.config as root on a fresh install
        home-manager.users.eric = hm: {
          xdg.configFile."eriz/credentials".source =
            hm.config.lib.file.mkOutOfStoreSymlink
              config.sops.templates."eriz-credentials".path;
        };
      };
    in
    {
      nixos.eriz = client;
      darwin.eriz = client;
    };
}
