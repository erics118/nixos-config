{
  flake.modules.homeManager.base = { repoFile, ... }: {
    xdg.configFile."latexmk/latexmkrc".source = repoFile "modules/eric/latex/latexmkrc";
  };
}
