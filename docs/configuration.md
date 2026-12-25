# Configuration

Settings come from environment variables. Some also have a flag, which wins over the
variable. `proxmox-mcp-server --help` lists them all.

## Proxmox

| Variable | Meaning |
| --- | --- |
| `PROXMOX_URL` | Address of the API, for example `https://pve.example.com:8006`. Required |
| `PROXMOX_TOKEN_ID` | The API token, as `user@realm!token`. Required |
| `PROXMOX_TOKEN_SECRET` | The token's secret. Required, or: |
| `PROXMOX_TOKEN_SECRET_FILE` | A file that holds the secret |
| `PROXMOX_CA_FILE` | The CA that signed Proxmox's certificate: `/etc/pve/pve-root-ca.pem` on any node, unless you installed your own certificate |
| `PROXMOX_INSECURE_SKIP_VERIFY` | `true` turns off certificate checks. Anyone on the network path can then steal the token, so prefer `PROXMOX_CA_FILE` |

A node's own certificate covers its host name and address. Use one of those in `PROXMOX_URL`.

## What the server may do

| Variable | Flag | Default | Meaning |
| --- | --- | --- | --- |
| `PROXMOX_MCP_MODE` | `--mode` | `read-only` | See [modes](#modes) |
| `PROXMOX_MCP_API_TOOLS` | `--api-tools` | none | See [one tool per API call](#one-tool-per-api-call) |
| `PROXMOX_MCP_UPLOAD_DIR` | `--upload-dir` | none | Directory whose files `upload_file` may upload to Proxmox. Without it, that tool is off |

### Modes

Each mode includes the ones before it:

| Mode | Allows |
| --- | --- |
| `read-only` | Reading, but not files or command output from inside guests |
| `operate` | Starting, stopping and rebooting guests; taking snapshots and backups |
| `manage` | Creating, changing, moving, restoring and deleting guests, their disks and snapshots; backup jobs, pools, and files on storages |
| `admin` | Everything else: nodes, storage, network, firewall, users and permissions, and running commands inside guests |

The [API reference](reference/api-calls.md) shows the mode of every call. The server refuses
calls that its copy of Proxmox's API definition doesn't have.

The mode is a second lock; the token's permissions are the first. An `admin` server with a
read-only token still can't change anything.

### One tool per API call

The assistant reaches every API call through `find_api_calls`, `describe_api_call`,
`api_read`, `api_write` and `api_delete`. To have calls as separate tools as well, for example
to allow or block them one by one in your client, name their groups:

```bash
proxmox-mcp-server --mode manage --api-tools qemu,lxc
```

The groups are `access`, `cluster`, `lxc`, `node`, `pools`, `qemu`, `storage` and `version`;
`all` adds every one. That is up to about 700 tools: many clients limit how many they accept,
and the descriptions use up the assistant's context. The five general tools are the better
choice for most.

## HTTP server

| Variable | Flag | Default | Meaning |
| --- | --- | --- | --- |
| `PROXMOX_MCP_TRANSPORT` | `--transport` | `stdio` | `http` to run as a shared server |
| `PROXMOX_MCP_LISTEN` | `--listen` | `127.0.0.1:8000` | Address to listen on. Anything but this computer needs an access token |
| `PROXMOX_MCP_TOKEN` | | | Access token that clients must send, at least 32 characters: `openssl rand -hex 32` |
| `PROXMOX_MCP_TOKEN_FILE` | | | A file that holds the access token |
| `PROXMOX_MCP_TLS_CERT`, `PROXMOX_MCP_TLS_KEY` | `--tls-cert`, `--tls-key` | | Certificate and key, to serve HTTPS |

MCP is at `/mcp`. `/healthz` answers `ok` without an access token.

## Logging

`PROXMOX_MCP_LOG_LEVEL` or `--log-level`: `debug`, `info` (the default), `warn` or `error`.
The log goes to standard error.
