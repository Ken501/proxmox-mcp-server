# Read-only setup

The assistant can see everything in your cluster and change nothing. Two things make sure of
that: the server offers no tool that changes anything, and Proxmox refuses changes from this
token.

## 1. Create a token in Proxmox

In a root shell on any Proxmox node:

```bash
pveum user add mcp-readonly@pve --comment "MCP server, read-only"
pveum acl modify / --users mcp-readonly@pve --roles PVEAuditor
pveum user token add mcp-readonly@pve mcp --privsep 0
```

The last command prints the token's secret as `value`. Proxmox shows it only once.

`--privsep 0` gives the token the same permissions as its user, which has only the ones
above.

## 2. Install the server

[Download it](../install/binary.md), or with Go:

```bash
go install github.com/Ken501/proxmox-mcp-server@latest
```

Copy Proxmox's CA certificate to your computer, so the server can check that it talks to
your Proxmox:

```bash
scp root@pve.example.com:/etc/pve/pve-root-ca.pem ~/pve-root-ca.pem
```

Skip this, and leave out `PROXMOX_CA_FILE` below, if your Proxmox has a certificate from a
public CA such as Let's Encrypt.

## 3. Connect your assistant

With Claude Code, put the secret from step 1 in place of `<secret>`:

```bash
claude mcp add proxmox \
  --env PROXMOX_URL=https://pve.example.com:8006 \
  --env PROXMOX_TOKEN_ID='mcp-readonly@pve!mcp' \
  --env PROXMOX_TOKEN_SECRET='<secret>' \
  --env PROXMOX_CA_FILE="$HOME/pve-root-ca.pem" \
  -- proxmox-mcp-server --mode read-only
```

[Other clients](../clients.md) take the same settings in a file. So do
[Docker](../install/docker.md) and a [shared server](../install/kubernetes.md).

## 4. Try it

> Give me an overview of my Proxmox cluster. Is anything wrong?

## Good to know

- `PVEAuditor` can read the whole configuration: guests, storage, network, firewall rules
  and users. The assistant's provider receives what it reads. The server
  [removes passwords](../security.md#secrets).
- Proxmox doesn't show backup files to this token: that takes `VM.Backup` and
  `Datastore.AllocateSpace`, which also allow making them. Backup jobs, and whether each
  backup worked, are visible.
- To show only some guests, give the role on a pool instead of on `/`:
  `pveum acl modify /pool/<pool> --users mcp-readonly@pve --roles PVEAuditor`.
