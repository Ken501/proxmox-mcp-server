# Connect your client

Either the client starts the server on your computer, or it connects to a shared server. These
examples use the read-only setup; for another one, change the token and the mode.

## Started on your computer

### Claude Code

```bash
claude mcp add proxmox \
  --env PROXMOX_URL=https://pve.example.com:8006 \
  --env PROXMOX_TOKEN_ID='mcp-readonly@pve!mcp' \
  --env PROXMOX_TOKEN_SECRET='<secret>' \
  --env PROXMOX_CA_FILE="$HOME/pve-root-ca.pem" \
  -- proxmox-mcp-server --mode read-only
```

This adds it to the current project, for you only. Put `--scope user` before `proxmox` to use
it in all your projects. Check it with `claude mcp list`.

### Claude Desktop

Open Settings → Developer → Edit Config, add this, and restart the app:

```json
{
  "mcpServers": {
    "proxmox": {
      "command": "proxmox-mcp-server",
      "args": ["--mode", "read-only"],
      "env": {
        "PROXMOX_URL": "https://pve.example.com:8006",
        "PROXMOX_TOKEN_ID": "mcp-readonly@pve!mcp",
        "PROXMOX_TOKEN_SECRET": "<secret>",
        "PROXMOX_CA_FILE": "/home/me/pve-root-ca.pem"
      }
    }
  }
}
```

If the app doesn't find the program, use its full path as `command`. On Windows, write
backslashes twice: `"C:\\Tools\\proxmox-mcp-server.exe"`.

### Cursor

The same as for Claude Desktop, in `~/.cursor/mcp.json`. To keep the secret out of the file,
write `"${env:PROXMOX_TOKEN_SECRET}"` and set that variable before Cursor starts.

### VS Code

In `.vscode/mcp.json`. VS Code asks for the secret, so it isn't in the file:

```json
{
  "inputs": [
    { "type": "promptString", "id": "proxmox-secret", "description": "Proxmox token secret", "password": true }
  ],
  "servers": {
    "proxmox": {
      "type": "stdio",
      "command": "proxmox-mcp-server",
      "args": ["--mode", "read-only"],
      "env": {
        "PROXMOX_URL": "https://pve.example.com:8006",
        "PROXMOX_TOKEN_ID": "mcp-readonly@pve!mcp",
        "PROXMOX_TOKEN_SECRET": "${input:proxmox-secret}",
        "PROXMOX_CA_FILE": "/home/me/pve-root-ca.pem"
      }
    }
  }
}
```

### Any other client

Run `proxmox-mcp-server` with these environment variables. It speaks MCP over standard input
and output.

## A shared server

For a server on [Kubernetes](install/kubernetes.md), [Docker Compose](install/docker.md) or
[systemd](install/systemd.md). It holds the Proxmox token; clients only need its address and
access token.

### Claude Code

```bash
claude mcp add --transport http proxmox https://mcp.example.com/mcp \
  --header "Authorization: Bearer <access token>"
```

### Cursor

```json
{
  "mcpServers": {
    "proxmox": {
      "url": "https://mcp.example.com/mcp",
      "headers": { "Authorization": "Bearer <access token>" }
    }
  }
}
```

### VS Code

```json
{
  "inputs": [
    { "type": "promptString", "id": "proxmox-access", "description": "Access token", "password": true }
  ],
  "servers": {
    "proxmox": {
      "type": "http",
      "url": "https://mcp.example.com/mcp",
      "headers": { "Authorization": "Bearer ${input:proxmox-access}" }
    }
  }
}
```

Clients that can only sign in with OAuth can't use a shared server yet.
