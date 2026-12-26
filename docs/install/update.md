# Update to a new version

The server never updates itself. The [releases](https://github.com/Ken501/proxmox-mcp-server/releases)
say what changed. To hear about new ones, choose **Watch → Custom → Releases** on the
repository's page.

Before `v1.0`, a new version may change settings or tools: read the notes of every release
between yours and the new one. Your settings and tokens aren't part of the program, so they stay
as they are.

## Which version do I have?

| Installed as | Command |
| --- | --- |
| Program | `proxmox-mcp-server --version` |
| Docker | `docker run --rm ghcr.io/ken501/proxmox-mcp-server:latest --version` |
| Kubernetes | `helm -n proxmox-mcp list` |

## Program

Install it again the way you did the first time:

- **Downloaded:** get the archive of the [latest release](binary.md#download), and replace the
  program.
- **With Go:**

  ```bash
  go install github.com/Ken501/proxmox-mcp-server@latest
  ```

  In the first minutes after a release, `@latest` can still be the version before. Name the
  version then, for example `@v0.2.0`.

Then restart your AI client: it keeps using the old version until it starts the server again. If
Windows says that the file is in use, close the client first.

## Docker

Started by your AI client: get the new image, then restart the client.

```bash
docker pull ghcr.io/ken501/proxmox-mcp-server:latest
```

With Compose, in the folder with `compose.yaml`:

```bash
docker compose pull
docker compose up -d
```

If you use a fixed tag, such as `v0.1.0`, change it first.

## Kubernetes

```bash
helm upgrade proxmox-mcp oci://ghcr.io/ken501/charts/proxmox-mcp-server \
  --namespace proxmox-mcp --reset-then-reuse-values
```

That installs the newest chart with its image, and keeps the values you set. It needs Helm 3.14
or newer. Add `--version 0.2.0` to choose a version. With Argo CD, change `targetRevision`.

To go back: `helm -n proxmox-mcp rollback proxmox-mcp`.

## systemd

Replace `/usr/local/bin/proxmox-mcp-server` with the [latest release](binary.md#download), then:

```bash
sudo systemctl restart proxmox-mcp-server
```

## Check that it works

Ask your assistant something simple, such as "Which Proxmox version do we run?". If it can't
reach the server, see [Troubleshooting](../troubleshooting.md).
