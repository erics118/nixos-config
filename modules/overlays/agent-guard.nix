{
  # the agent guard hooks, built from modules/eric/ai/guard
  flake.overlays.agent-guard = final: _: {
    agent-guard = final.buildGoModule {
      pname = "agent-guard";
      version = "0";
      src = ../eric/ai/guard;
      vendorHash = "sha256-5Ek77w2lFWehxLcQDOte4Gc4fiAzCdrTt6UGHY6JOlE=";
      # with no email set, git looks up the host's domain name, which can hang for seconds a call on macOS
      preCheck = "export EMAIL=test@example.invalid";
      # the check cases build git repos, dry-run just recipes, and load an .envrc for treefmt-on-edit
      nativeCheckInputs = [
        final.direnv
        final.git
        final.just
      ];
      meta.mainProgram = "agent-guard";
    };
  };
  perSystem = { pkgs, ... }: { packages.agent-guard = pkgs.agent-guard; };
}
