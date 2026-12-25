# Dev setup

The assistant gets its own area: a resource pool in which it can create, change, start,
snapshot, back up and delete guests. It can't see or touch guests outside the pool, and it
can't change nodes, storage settings, the network or users. Proxmox enforces this.

## 1. Create a pool and a token in Proxmox

In a root shell on any Proxmox node. Change `local-lvm` to the storage for new disks, and
repeat that line for each storage the assistant may use:

```bash
pveum pool add dev --comment "Guests the MCP server may change"
pveum user add mcp-dev@pve --comment "MCP server, development"
pveum acl modify /pool/dev --users mcp-dev@pve --roles PVEVMAdmin,PVEPoolUser
pveum acl modify /storage/local-lvm --users mcp-dev@pve --roles PVEDatastoreUser
pveum acl modify /sdn/zones/localnetwork --users mcp-dev@pve --roles PVESDNUser
pveum user token add mcp-dev@pve mcp --privsep 0
```

The last command prints the token's secret as `value`. Proxmox shows it only once.

`localnetwork` covers the ordinary bridges, such as `vmbr0`. To allow only that one, use
`/sdn/zones/localnetwork/vmbr0`.

To let the assistant clone a template from outside the pool, share that template, here 9000:

```bash
pveum acl modify /vms/9000 --users mcp-dev@pve --roles PVETemplateUser
```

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
  --env PROXMOX_TOKEN_ID='mcp-dev@pve!mcp' \
  --env PROXMOX_TOKEN_SECRET='<secret>' \
  --env PROXMOX_CA_FILE="$HOME/pve-root-ca.pem" \
  -- proxmox-mcp-server --mode manage
```

[Other clients](../clients.md) take the same settings in a file. So do
[Docker](../install/docker.md) and a [shared server](../install/kubernetes.md).

## 4. Try it

> Clone template 9000 to a new VM called test1 in the pool dev, give it 2 cores and 4 GB of
> memory, and start it.

## Good to know

- New guests must name the pool, or Proxmox refuses them. Tell the assistant, for example in
  your project's instructions: "Create Proxmox guests in the pool `dev`."
- Tools about the whole cluster, such as `get_cluster_status`, fail with this token. To let
  the assistant see everything but still change only the pool, add
  `pveum acl modify / --users mcp-dev@pve --roles PVEAuditor`.
- A pool doesn't limit how much CPU, memory or disk its guests use.
- To let the assistant run commands inside its guests through the QEMU guest agent, use
  `--mode admin`. The token still can't leave the pool.
