{ inputs, ... }: {
  # the rex app runs the mac's server, so the mac takes only the cli, its ~/.terminfo entry, and its ssh guard.
  # config stays unset, since init.lua is linked live below
  flake.modules.homeManager.darwin = {
    imports = [ inputs.rex.homeModules.default ];
    programs.rex.enable = true;
  };

  # a separate process, since rex sends init.lua no events.
  # rex do exits when the server stops, and the loop then waits for the next server
  flake.modules.darwin.base.launchd.user.agents.rex-first-session.serviceConfig = {
    ProgramArguments = [
      "/bin/sh"
      "-c"
      ''
        until [ -S "$HOME/Library/Application Support/rex/server.sock" ]; do sleep 1; done
        exec "$HOME/Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex" \
          --autostart=false do ${./rex/first-session.lua} --all
      ''
    ];
    RunAtLoad = true;
    KeepAlive = true;
    StandardOutPath = "/Users/eric/Library/Logs/rex-first-session.log";
    StandardErrorPath = "/Users/eric/Library/Logs/rex-first-session.log";
  };

  # cmd-a is the app's edit > select all menu item, not a rex shortcut that init.lua can unbind.
  # it moves to cmd-ctrl-opt-shift-f20 (appkit's \uf717), which no mac keyboard has.
  # nix strings can't hold the \0 that usually clears a menu key
  flake.modules.darwin.base.system.defaults.CustomUserPreferences."com.superlogical.rex".NSUserKeyEquivalents."Select All" =
    builtins.fromJSON ''"@^~$\uf717"'';

  flake.modules.homeManager.base =
    {
      config,
      lib,
      pkgs,
      repoFile,
      ...
    }:
    {
      # the linux copy of the launchd agent above.
      # its connection keeps a server running that --exit-empty would stop once its last session closes
      systemd.user.services.rex-first-session = lib.mkIf pkgs.stdenv.hostPlatform.isLinux {
        Unit = {
          Description = "Name the first Rex session";
          StartLimitIntervalSec = 0;
        };
        Service = {
          ExecStart = pkgs.writeShellScript "rex-first-session" ''
            until [ -S "$XDG_RUNTIME_DIR/rex/server.sock" ]; do sleep 1; done
            exec /run/current-system/sw/bin/rex --autostart=false do ${./rex/first-session.lua} --all
          '';
          Restart = "always";
          RestartSec = 1;
        };
        Install.WantedBy = [ "default.target" ];
      };

      # files are linked one by one, since rex writes its own such as terminfo-hosts into ~/.config/rex.
      # rex/catppuccin-mocha.conf is not linked: the app keeps its own copy, imported with Import Theme File
      home.file.".config/rex/init.lua".source = repoFile "modules/eric/cli/rex/init.lua";

      # rex itself comes from PATH, so a rex terminal uses the rex matching its server
      home.packages = [
        (pkgs.writeShellApplication {
          name = "rext";
          runtimeInputs = [
            config.programs.sesh.package
            pkgs.fzf
            pkgs.git
            pkgs.jq
          ];
          text = builtins.readFile ./rex/rext.sh;
        })
      ];
    };
}
