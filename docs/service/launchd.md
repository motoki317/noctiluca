# launchd

## Install

Save [contrib/noctiluca.plist](https://github.com/motoki317/noctiluca/blob/main/contrib/noctiluca.plist) as `~/Library/LaunchAgents/noctiluca.plist`, and replace each `/Users/you` with your home directory, because launchd does not expand `~` or `$HOME`. It runs `~/.local/bin/noctiluca` with `~/.config/noctiluca/config.yaml`, restarts noctiluca after a failure, and writes the log to `~/Library/Logs/noctiluca.log`.

```sh
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/noctiluca.plist
tail -f ~/Library/Logs/noctiluca.log
launchctl kickstart -k gui/$(id -u)/noctiluca  # restart
```

## Upgrade

Replace `~/.local/bin/noctiluca` with the new release (`noctiluca_darwin_arm64.tar.gz`), keeping the old binary, and restart with `launchctl kickstart -k gui/$(id -u)/noctiluca`.

## Crashes

If noctiluca crashes, the model CLI and the commands that it started can keep running. noctiluca starts each in its own process group, and launchd cleans up only noctiluca's group.
