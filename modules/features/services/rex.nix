{ inputs, ... }: {
  flake.modules.nixos.rex = {
    imports = [ inputs.rex.nixosModules.default ];

    # rex for mac reaches this host at https://<host>.<tailnet>.ts.net, on serve's default port 7297
    services.rex.loginServer = {
      enable = true;
      # only eric's own tailscale logins, so other people on tailnets the host is shared into get no account
      # erics118@github is the login on the cornellev tailnet, which narwhal and turtle are shared into
      accounts.eric.principals = [
        "tailscale:ericshen118@gmail.com"
        "tailscale:erics118@github"
      ];
      tailscaleServe.enable = true;
    };
  };
}
