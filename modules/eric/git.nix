{
  flake.modules.homeManager.base =
    { pkgs, lib, ... }:

    let
      inherit (pkgs.stdenv.hostPlatform) isDarwin;
    in
    {
      programs.git = {
        enable = true;
        ignores = [
          # general
          "*~"
          "*.sw?"
          # macos
          ".DS_Store"
          ".localized"
          "__MACOSX/"
          ".AppleDouble"
          "._*"
          ".LSOverride"
          "Icon\r"
          "*.icloud"
          # windows
          "Thumbs.db"
          "ehthumbs.db"
          "Desktop.ini"
          # claude
          "**/.claude/*.local.*"
          "**/.claude/worktrees/"
          "CLAUDE.local.md"
          # nix
          ".direnv/"
          ".devenv/"
          # latex: latexmk aux_dir and latexindent cruft dir
          ".latex-aux/"
          # misc
          ".cache/"
          ".eric/"
          # env
          ".env"
          ".env.*"
          "!.env.example"
          ".antigravitycli"
        ];
        lfs = {
          enable = true;
        };
        attributes = [ "*.pdf diff=pdf" ];
        settings = {
          user = {
            name = "erics118";
            email = "52634785+erics118@users.noreply.github.com";
            signingkey = "~/.ssh/id_ed25519_github_erics118.pub";
          };
          init.defaultBranch = "main";
          color.ui = "auto";
          # explicit CA bundle so git's OpenSSL works even when the
          # NIX_SSL_CERT_FILE env var is stripped (e.g. by homebrew)
          http.sslCAInfo = lib.mkIf isDarwin "/etc/ssl/certs/ca-certificates.crt";
          core = {
            editor = "nvim";
            ignorecase = false;
            # status skips rereading folders whose mtime is unchanged
            untrackedCache = true;
          };
          pull.ff = "only";
          push.autoSetupRemote = true;
          branch.autoSetupMerge = "simple";
          fetch.prune = true;
          # commands that write objects pack the loose ones once there are 100 (maintenance.loose-objects.auto).
          # without it, the default auto maintenance leaves loose objects alone
          maintenance.loose-objects.enabled = true;
          rerere.enabled = true;
          rebase.autoStash = true;
          diff.colorMoved = "zebra";
          diff.tool = "nvimdiff";
          # pdfs diff as their extracted text
          diff.pdf.textconv = "${pkgs.writeShellScript "pdf-textconv" ''exec ${pkgs.poppler-utils}/bin/pdftotext -layout "$1" -''}";
          commit.gpgsign = true;
          gpg = {
            format = "ssh";
            ssh.program = lib.mkIf isDarwin "/Applications/1Password.app/Contents/MacOS/op-ssh-sign";
          };
          merge = {
            conflictStyle = "zdiff3";
          };
          mergetool.prompt = false;
          alias = {
            tokei = "!tokei --vcs=git";
            lg = "log --graph --pretty=format:'%Cred%h%Creset -%C(auto)%d%Creset %s %Cgreen(%cr) %C(bold blue)<%an>%Creset' --abbrev-commit";
            pushf = "push --force-with-lease --force-if-includes";
          };
        };
      };

      programs.delta = {
        enable = true;
        enableGitIntegration = true;
        options = {
          navigate = true;
          line-numbers = true;
          hyperlinks = true;
          tabs = 4;
          # match nvim's LineNr
          line-numbers-zero-style = "#45475a";
          line-numbers-left-style = "#45475a";
          line-numbers-right-style = "#45475a";
          # the Δ file header already names the file, and the path wraps the box in narrow panes
          hunk-header-style = "line-number syntax";
          # bat's theme from cli-tools.nix, which overrides the catppuccin feature's stock one
          syntax-theme = "Catppuccin Mocha Nvim";
        };
      };

      programs.gh = {
        enable = true;
        gitCredentialHelper.enable = true;
        settings = {
          git_protocol = "ssh";
          aliases = {
            co = "pr checkout";
          };
        };
        extensions = with pkgs; [
          gh-actions-lock
          gh-markdown-preview
          gh-notify
          gh-skyline
        ];
      };
    };
}
