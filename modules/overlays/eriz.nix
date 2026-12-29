{ inputs, ... }: {
  flake.overlays.eriz = final: _: {
    eriz = inputs.eriz-links-src.packages.${final.stdenv.hostPlatform.system}.eriz;
  };
}
