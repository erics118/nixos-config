{
  flake.modules.homeManager.base = { pkgs, lib, ... }: {
    home = {
      packages =
        with pkgs;
        [
          # nix
          nixd
          nil # some things require nil for some reason
          statix
          cachix
          deadnix
          home-manager

          # system-wide formatters
          nixfmt
          shfmt

          # global languages/toolchains
          nodejs_24
          python3

          # apps
          _1password-cli

          # system utilities
          nmap
          dust
          doggo
          gping
          rsync
          killall
          ccache
          autossh
          openconnect

          # development
          hyperfine
          onefetch
          yq-go
          tokei
          railway
          docker-sbx
          screen
          poppler-utils # pdf rendering
          mupdf # mutool: pdf rendering and splitting
          imagemagick # contact sheets of rendered pages
          ocrmypdf # ocr for scanned pdfs
          pandoc # html notes to text
          pkgs.inputs.mddog.mddog # markdown viewer
          glow # markdown viewer
          serve
          mosh

          # fonts
          nerd-fonts.hack
        ]
        ++ lib.optionals stdenv.hostPlatform.isDarwin [
          # gnu tools under their plain names, ahead of the BSD ones macOS ships
          coreutils
          gnused
          gawk
          gnugrep

          # cli tools
          terminal-notifier
          blueutil

          # fonts
          sketchybar-app-font

          # development
          lua5_5 # for sketchybar
        ]
        ++ lib.optionals stdenv.hostPlatform.isLinux [
          # sandboxing
          bubblewrap
        ];

      sessionPath = [ "$HOME/.local/bin" ];

      stateVersion = "25.11";
    };
  };
}
