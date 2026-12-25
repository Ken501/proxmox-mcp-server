# Full admin setup

The assistant can do everything an API token can: guests, storage, network, firewall, users,
backups and the nodes themselves.

> [!CAUTION]
> A mistake can take down or delete anything in the cluster. Keep backups somewhere this
> token can't reach, and keep your client asking before it runs a tool that changes
> something. If the assistant only needs to manage some guests, use the [dev setup](dev.md).

## 1. Create a token in Proxmox

In a root shell on any Proxmox node:

```bash
pveum user add mcp-admin@pve --comment "MCP server, full access"
pveum acl modify / --users mcp-admin@pve --roles Administrator
pveum user token add mcp-admin@pve mcp --privsep 0
```

The last command prints the token's secret as `value`. Proxmox shows it only once. To make
the token expire after 90 days, add `--expire $(date -d '+90 days' +%s)`.

Use a separate user rather than a token of `root@pam`: Proxmox's task log then shows what
the assistant did, and one command locks it out: `pveum user modify mcp-admin@pve --enable 0`.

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
  --env PROXMOX_TOKEN_ID='mcp-admin@pve!mcp' \
  --env PROXMOX_TOKEN_SECRET='<secret>' \
  --env PROXMOX_CA_FILE="$HOME/pve-root-ca.pem" \
  -- proxmox-mcp-server --mode admin
```

[Other clients](../clients.md) take the same settings in a file. So do
[Docker](../install/docker.md) and a [shared server](../install/kubernetes.md).

## 4. Try it

> Which guests have no backup job? Suggest one that covers them, and create it after I agree.

## Good to know

- Calls that can interrupt a service or lose data need a
  [confirmation](../reference/tools.md#confirming-dangerous-calls). It protects against
  mix-ups, not against a wrong plan.
- Some calls work only for `root@pam` logged in with a password, never with a token. The
  [API reference](../reference/api-calls.md) lists them.
- For something in between, `--mode operate` can start, stop, snapshot and back up guests,
  and `--mode manage` can also create, change and delete them. See
  [modes](../configuration.md#modes).
