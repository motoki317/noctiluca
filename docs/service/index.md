# Run as a service

A service manager starts noctiluca and restarts it after a failure. Choose one:

| Manager | Runs |
|---|---|
| [systemd](systemd.md) | On Linux, from boot |
| [launchd](launchd.md) | On macOS, while you are logged in |
| [Docker](docker.md) | In a container, whenever Docker runs |

All three use `~/.config/noctiluca/config.yaml` from the [Quickstart](../quickstart.md). Stop the noctiluca process in your terminal before you start the service.
