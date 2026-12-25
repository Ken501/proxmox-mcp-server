# Troubleshooting

**`certificate signed by unknown authority`**: Proxmox uses its own CA. Copy
`/etc/pve/pve-root-ca.pem` from a node and set `PROXMOX_CA_FILE` to it.

**`certificate is valid for ..., not ...`**: use a name or address from the certificate in
`PROXMOX_URL`.

**`Proxmox answered 401`**: the token ID or secret is wrong, or the token expired. The ID looks
like `mcp-readonly@pve!mcp`. In a shell, put it in single quotes, or `!` may be replaced.

**`Proxmox answered 403`**: the token lacks the permission in the message. Show what it has with
`pveum user token permissions mcp-readonly@pve mcp`. If the user has a permission but the token
doesn't, the token was created with privilege separation: recreate it with `--privsep 0`, or
give the token its own permissions with `pveum acl modify <path> --tokens ...`.

**A list is empty or a guest is missing**: Proxmox leaves out what the token may not see.
Backups need `VM.Backup` on the guest and `Datastore.AllocateSpace` on the storage.

**The assistant lacks a tool**: the [mode](configuration.md#modes) doesn't allow it. Restart the
client after changing it.

**`refuses API tokens`**: Proxmox accepts this call only from a user who logged in with a
password. Use Proxmox's web interface.

**No IP addresses for a VM**: install `qemu-guest-agent` in it, turn on the agent in the VM's
options, and shut the VM down and start it again.

**The client can't start the server**: run the same command in a terminal. It prints what is
wrong, or waits for input if all is well. `--log-level debug` tells more.

**The HTTP server answers 401**: the access token is missing or wrong.
