{
  # stands in for the nixos-config-private and rex inputs in jobs that must not hold their logins
  # the public modules read these secrets and options, which the real inputs declare
  outputs =
    _:
    let
      sops = {
        # sops-nix wants a file, and skips reading it
        defaultSopsFile = ./flake.nix;
        validateSopsFiles = false;
        age.sshKeyPaths = [ "/etc/ssh/ssh_host_ed25519_key" ];
        secrets = {
          "nix/access_tokens" = { };
          "rex/package_token" = { };
          "ntfy/token" = { };
          "eriz/client_id" = { };
          "eriz/client_secret" = { };
        };
      };
      anything = lib: lib.mkOption { type = lib.types.anything; };
    in
    {
      flakeModules.default.flake.modules = {
        nixos.sops = { inherit sops; };
        darwin.sops = { inherit sops; };
      };

      nixosModules.default = { lib, ... }: { options.services.rex = anything lib; };
      homeModules.default = { lib, ... }: { options.programs.rex = anything lib; };
    };
}
