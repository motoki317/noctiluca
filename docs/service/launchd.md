# launchd

[contrib/noctiluca.plist](https://github.com/motoki317/noctiluca/blob/main/contrib/noctiluca.plist) is a launch agent that runs `~/.local/bin/noctiluca`.

## Install

launchd does not expand `~` or `$HOME`, so the `sed` command puts your home directory in the plist:

```sh
mkdir -p ~/Library/LaunchAgents && cd ~/Library/LaunchAgents
curl -fsSL https://raw.githubusercontent.com/motoki317/noctiluca/main/contrib/noctiluca.plist \
  | sed "s|/Users/you|$HOME|g" > noctiluca.plist
launchctl bootstrap gui/$(id -u) noctiluca.plist
tail -f ~/Library/Logs/noctiluca.log
```

## PATH and environment {#path}

The plist runs `sh -c` to load `~/.config/noctiluca/environment` if it exists. Keep tokens in this file (mode 0600), not in the plist. The shell executes the file, so use shell syntax and only include lines you trust.

launchd does not read your login shell's `PATH`. If the plist's `PATH` does not include Git or the model CLI, add the missing directory to `PATH` in the plist. To reload the plist, run `launchctl bootout gui/$(id -u)/noctiluca`, then repeat the `bootstrap` command.

## Start at boot without a login session

Use a LaunchDaemon instead of a LaunchAgent. If the agent is already loaded, run `launchctl bootout gui/$(id -u)/noctiluca` and remove its plist from `~/Library/LaunchAgents`.

1. Prepare the same plist outside `LaunchAgents`. Add `UserName` (your account's short name) to the outer `dict` and `HOME` (your absolute home directory) to `EnvironmentVariables`.
2. Use a credential that works with a locked login keychain, such as a [Claude Code token](../models/claude-code.md#sign-in).
3. Install the plist as root:

   ```sh
   sudo install -o root -g wheel -m 644 noctiluca.plist /Library/LaunchDaemons/
   sudo launchctl bootstrap system /Library/LaunchDaemons/noctiluca.plist
   ```

For restarts, use `sudo launchctl kickstart -k system/noctiluca`.

## Upgrade

A restart [stops the agent's running commands](../overview.md#shutdown-and-restart). If the [release notes](https://github.com/motoki317/noctiluca/releases) change the config, keep a copy of the old one first.

```sh
cp ~/.local/bin/noctiluca ~/.local/bin/noctiluca.old
curl -fsSL https://github.com/motoki317/noctiluca/releases/latest/download/noctiluca_darwin_arm64.tar.gz \
  | tar -xz -C ~/.local/bin noctiluca
launchctl kickstart -k gui/$(id -u)/noctiluca
```

To roll back, restore the old binary and your old config, and run `launchctl kickstart -k gui/$(id -u)/noctiluca` again.

## After a crash

launchd stops only noctiluca's own process group, so the model CLI and the commands that it started can keep running. Stop them manually.
