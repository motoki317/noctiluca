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

## PATH and tokens {#path}

launchd does not read your login shell's `PATH`. If Git or the model CLI is not in `~/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin`, `/usr/bin`, or `/bin`, add its directory to the `PATH` line in `~/Library/LaunchAgents/noctiluca.plist`. Then run `launchctl bootout gui/$(id -u)/noctiluca` and run the `bootstrap` command again.

launchd has no environment file. Give tokens in the config with [`file`](../configuration.md#tokens), not `env`.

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
