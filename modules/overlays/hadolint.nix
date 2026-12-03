{
  # hadolint's deps reject GHC 9.12's time and Cabal-syntax, NixOS/nixpkgs#594855
  # remove once hadolint builds from nixos-unstable without this
  flake.overlays.hadolint = final: prev: {
    haskell = prev.haskell // {
      packageOverrides = final.lib.composeExtensions prev.haskell.packageOverrides (
        _: hprev: {
          language-docker = final.haskell.lib.doJailbreak hprev.language-docker;
          spdx = final.haskell.lib.doJailbreak hprev.spdx;
        }
      );
    };
  };
}
