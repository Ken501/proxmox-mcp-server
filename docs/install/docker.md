# Install with Docker

The image is `ghcr.io/ken501/proxmox-mcp-server`, for amd64 and arm64. `latest` is the newest
release; use a tag such as `v0.1.0` to stay on one.

## Started by your AI client

Nothing to install: use `docker` as the command in your client's settings. For Claude Code:

```bash
claude mcp add proxmox \
  --env PROXMOX_URL=https://pve.example.com:8006 \
  --env PROXMOX_TOKEN_ID='mcp-readonly@pve!mcp' \
  --env PROXMOX_TOKEN_SECRET='<secret>' \
  -- docker run --rm -i \
     -e PROXMOX_URL -e PROXMOX_TOKEN_ID -e PROXMOX_TOKEN_SECRET \
     -e PROXMOX_CA_FILE=/ca.pem -v "$HOME/pve-root-ca.pem:/ca.pem:ro" \
     ghcr.io/ken501/proxmox-mcp-server:latest --mode read-only
```

`-i` is needed: the client talks to the server through its standard input. The server in the
container runs as user 65532, so that user must be able to read the CA file
(`chmod 644`).

## As a server, with Compose

Take [compose.yaml](../../deploy/compose.yaml) and [.env.example](../../deploy/.env.example):

```bash
base=https://raw.githubusercontent.com/Ken501/proxmox-mcp-server/main/deploy
curl -fsSLO "$base/compose.yaml"
curl -fsSL -o .env "$base/.env.example"
chmod 600 .env
```

Fill in `.env`, then start it:

```bash
docker compose up -d
```

It listens on `http://127.0.0.1:8000/mcp`, and clients must send the access token from `.env`.
If Proxmox uses its own CA, which is the default, add this to the service:

```yaml
    environment:
      PROXMOX_CA_FILE: /ca.pem
    volumes:
      - ./pve-root-ca.pem:/ca.pem:ro
```

To reach it from other computers, put a reverse proxy with HTTPS in front. Without HTTPS, the
access token crosses the network readable.

## Next

[Connect your client](../clients.md). For later: [how to update](update.md).
