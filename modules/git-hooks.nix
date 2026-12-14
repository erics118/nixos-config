{
  perSystem = {
    pre-commit = {
      # treefmt is already its own flake check
      check.enable = false;
      # a shell-created file skips the format-on-edit hook, so check formatting before it leaves the machine
      settings.hooks.treefmt = {
        enable = true;
        stages = [ "pre-push" ];
      };
    };
  };
}
