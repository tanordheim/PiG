# PiG development shell

Run this once from the root of each new worktree, or use it as the post-create hook for trusted checkouts:

```sh
nix develop --command bash -ec './automation/ci/install-npm-toolchain.sh; make upstream-mirror'
```

The hook installs the repository's locked npm in the worktree. It builds and checks the pinned Pi oracle and prepares `.upstream/current`. The first run needs network access. Later worktrees reuse PiG's source build and locked npm trees from the user cache. Run the hook again after a pin or lockfile change.

Use `nix develop` for an interactive shell or `nix develop --command <command> …` for individual commands. A post-create hook cannot change the environment of later processes. To load the shell with direnv, add these lines to the worktree's local `.envrc`, review it and run `direnv allow`:

```sh
watch_file automation/dev/toolchains.lock .node-version nix/dev-shell.nix
use flake
```

The shell supplies the official Node binary and the exact zstd encoder that PiG checks. It puts the worktree's npm first on `PATH`, sets `PIG_ZSTD`, and keeps the Go caches available when tests change `HOME`. It uses the host's Go, Git, Make and Python. See [development requirements](../docs/site/docs/development.md) for the other toolchains.

When changing `.node-version`, update the four archive hashes in `nix/dev-shell.nix` from that release's `SHASUMS256.txt` on nodejs.org. The zstd source and checksum come from `automation/dev/toolchains.lock`.
