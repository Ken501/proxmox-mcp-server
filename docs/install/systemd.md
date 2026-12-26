# Install as a systemd service

A shared server on a Linux machine or VM that reaches the Proxmox API. Better not on a
Proxmox node itself.

1. [Install the program](binary.md) as `/usr/local/bin/proxmox-mcp-server`.
2. Write the settings:

   ```bash
   sudo install -d -m 700 /etc/proxmox-mcp-server
   sudo install -m 600 /dev/null /etc/proxmox-mcp-server/env
   sudoedit /etc/proxmox-mcp-server/env
   ```

   ```ini
   PROXMOX_URL=https://pve.example.com:8006
   PROXMOX_TOKEN_ID=mcp-readonly@pve!mcp
   PROXMOX_TOKEN_SECRET=<secret>
   # If Proxmox uses its own CA. Every user must be able to read the file
   PROXMOX_CA_FILE=/usr/local/share/pve-root-ca.pem
   # The access token clients must send. Create one with: openssl rand -hex 32
   PROXMOX_MCP_TOKEN=<access token>
   PROXMOX_MCP_MODE=read-only
   PROXMOX_MCP_LISTEN=127.0.0.1:8000
   ```

3. Start the [service](../../deploy/systemd/proxmox-mcp-server.service):

   ```bash
   sudo curl -fsSL -o /etc/systemd/system/proxmox-mcp-server.service \
     https://raw.githubusercontent.com/Ken501/proxmox-mcp-server/main/deploy/systemd/proxmox-mcp-server.service
   sudo systemctl daemon-reload
   sudo systemctl enable --now proxmox-mcp-server
   ```

`journalctl -u proxmox-mcp-server` shows the log. To reach the service from other computers,
put a reverse proxy with HTTPS in front of it.

Next: [connect your client](../clients.md#a-shared-server). For later: [how to update](update.md).
