#!/bin/sh
# Prepares the test container: the users from docs/setups, and guests to work with.
# Prints one line per setup: name, token ID, secret.
set -e
exec 3>&1 >&2

pvesm set local --content iso,vztmpl,backup,images,rootdir,import,snippets
ip link add vmbr0 type bridge
ip link set vmbr0 up

# docs/setups/read-only.md
pveum user add mcp-readonly@pve
pveum acl modify / --users mcp-readonly@pve --roles PVEAuditor
# docs/setups/admin.md
pveum user add mcp-admin@pve
pveum acl modify / --users mcp-admin@pve --roles Administrator
# docs/setups/dev.md
pveum pool add dev
pveum user add mcp-dev@pve
pveum acl modify /pool/dev --users mcp-dev@pve --roles PVEVMAdmin,PVEPoolUser
pveum acl modify /storage/local --users mcp-dev@pve --roles PVEDatastoreUser
pveum acl modify /sdn/zones/localnetwork --users mcp-dev@pve --roles PVESDNUser

for setup in readonly admin dev; do
  pveum user token add "mcp-$setup@pve" mcp --privsep 0 --output-format json |
    python3 -c 'import json, sys; t = json.load(sys.stdin); print(sys.argv[1], t["full-tokenid"], t["value"])' "$setup" >&3
done

qm create 200 --name prod --memory 128 --kvm 0
qm create 300 --name dev1 --memory 128 --kvm 0 --scsi0 local:1,format=qcow2 --net0 virtio,bridge=vmbr0 --cipassword not-a-real-secret --pool dev
