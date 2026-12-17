# nixos-config

- Eric pushes work straight to `main`, with no pull request. Never open or suggest one
- Eric commits to local `main` before pushing, so `origin/main` can be missing his commits. Before rebasing a branch or handing him a push to `main`, run `git log origin/main..main`. If it lists commits, build on local `main`, and tell him the push carries them too
- Managed files use `repoFile` or `repoFileAll` from `modules/features/base/flake-link.nix`. `repoFile path` is `mkOutOfStoreSymlink "~/nixos-config/<path>"`. So the chain is target -> `/nix/store/...-home-manager-files/<target>` -> `/nix/store/...-hm_<name>` -> the repo file. `repoFileAll dir target` makes one such symlink per git-tracked file that existed in `dir` at eval time. `privateFile` and `privateFileAll` do the same for the private repo at `~/nixos-config-private`
- An edit to a file whose `realpath` lands in this repo or `~/nixos-config-private` is live at once. A new file is live only inside a directory linked whole. `just switch` is needed only for a target that doesn't resolve into the repo yet: a new managed file, a new file in a directory linked per file, or nix-generated content
- Run the switch recipe only when Eric asks, or when he needs the result live now, and say why in one line. Otherwise list "switch pending" under **Remaining**
- You only need to stage a new file being created, and when you do, stage only the file, not the content (`git add -N <path>`), so the flake can see it. Staging is not permission to commit
- Files read with `builtins.readFile` or `source = ./...` are copied into the store, so editing them needs `just switch`
- A module that takes no arguments is a plain attrset, not a function that ignores them (`_: { ... }`)
- import-tree loads every `.nix` file under `modules/` as a flake module, except paths with a `/_` segment. A plain nix expression there, such as a `callPackage` file, breaks evaluation
- The agent guard hooks are the Go program in `modules/eric/ai/guard/`, packaged by `modules/overlays/agent-guard.nix`. A change there goes live only with `just switch`. With `go` from the devShell, `go test ./...` in `modules/eric/ai/guard` runs each check's cases and `bash modules/eric/ai/hooks/test.sh` tests the hook scripts, both against the working tree's copy. `guard/checks.go` there lists the checks
- Check the platform with `pkgs.stdenv.hostPlatform.isDarwin` or `.isLinux`, never by matching the `system` string
- Prefer a declarative nix-darwin or home-manager module (a launchd agent, a nix package) over imperative setup or a hand-cloned repo
- When a nix-managed symlink replaces an existing config dir, move the old one to `<dir>.bak`, never delete it. Only the user removes the `.bak`
- Scripts that run only on the user's machines can use zsh-isms. Keep POSIX `sh` for CI, containers, and anything distributed
- In the agent stack (`modules/eric/ai/`), only Claude is maintained. Codex stays for the `consulting-codex` skill, and pi is unmaintained. Don't flag, fix, or test for Codex or pi unless asked
