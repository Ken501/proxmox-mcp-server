# proxmox-mcp-server

An [MCP](https://modelcontextprotocol.io) server that lets AI assistants such as Claude,
Cursor and GitHub Copilot work with [Proxmox VE](https://www.proxmox.com/en/proxmox-virtual-environment).
Ask things like:

- "Which guests use the most memory, and is any node short on it?"
- "Did last night's backups work? If one failed, why?"
- "Take a snapshot of `web1`, then give it 4 more GB of memory."

**What makes it useful**

- **The whole API.** Friendly tools for everyday work, plus every Proxmox VE API call that
  an API token can make: 691 of the 716 in Proxmox VE 9.3.
  [The other 25](docs/reference/api-calls.md) refuse tokens or open a console.
- **Safe by default.** It starts [read-only](docs/configuration.md#modes). You choose how
  much more it may do, and calls that can lose data must name the guest they affect.
- **API tokens only.** It never sees a Proxmox password, and Proxmox itself enforces the
  token's permissions.
- **One small program**, for Linux, macOS, Windows, Docker and Kubernetes.

## Get started

Pick a setup. Each page goes from nothing to a working assistant, with commands to copy:

| Setup | The assistant can | Good for |
| --- | --- | --- |
| [**Read-only**](docs/setups/read-only.md) | see everything, change nothing | monitoring, questions, a first try |
| [**Dev**](docs/setups/dev.md) | create, change and delete guests in one resource pool, and touch nothing else | experiments, test VMs |
| [**Full admin**](docs/setups/admin.md) | do everything an API token can | managing the whole cluster |

Not sure? Start with read-only. You can switch later.

## Install

| Way | Runs | Page |
| --- | --- | --- |
| Program | on your computer, started by your AI client | [Binary or `go install`](docs/install/binary.md) |
| Docker | on your computer, or on a server with Compose | [Docker](docs/install/docker.md) |
| Kubernetes | as a shared server | [Helm](docs/install/kubernetes.md) |
| systemd | as a shared server | [systemd](docs/install/systemd.md) |

Then [connect your client](docs/clients.md): Claude Code, Claude Desktop, VS Code, Cursor.

Already installed? [Update to a new version](docs/install/update.md).

## Documentation

- [Configuration](docs/configuration.md): every setting, and the four modes
- [Tools](docs/reference/tools.md): what the assistant can call
- [API calls](docs/reference/api-calls.md): every Proxmox call, the mode it needs, and which need confirmation
- [Security](docs/security.md): what protects your cluster, and what doesn't
- [Troubleshooting](docs/troubleshooting.md)
- [Development](docs/development.md)

## Status

Early: `v0.x` may change between releases. Tests run against a real Proxmox VE 9.3 with one
node, in a container. Not tested yet: clusters of several nodes, so migration and high
availability; Ceph; running LXC containers; and Proxmox VE 8, where calls that are new in 9
fail.

## Versioning

Releases follow [semantic versioning](https://semver.org). Merging a pull request releases
the version its label asks for: `release:major`, `release:minor`, `release:patch` (the
default) or `release:skip` for none. Each release publishes the image, the chart and the
binaries.

## License

[GPL-3.0](LICENSE). The API definition comes from Proxmox; see [NOTICE](NOTICE). This
project is not affiliated with Proxmox Server Solutions GmbH.
