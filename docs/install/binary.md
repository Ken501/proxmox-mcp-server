# Install the program

Your AI client starts the program when it needs it and stops it afterwards. Nothing listens
on the network.

## Download

Get the archive for your system from the
[latest release](https://github.com/Ken501/proxmox-mcp-server/releases/latest). On Linux and
macOS:

```bash
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
curl -fsSLO "https://github.com/Ken501/proxmox-mcp-server/releases/latest/download/proxmox-mcp-server_${os}_${arch}.tar.gz"
tar -xzf "proxmox-mcp-server_${os}_${arch}.tar.gz" ./proxmox-mcp-server
sudo install -m 755 proxmox-mcp-server /usr/local/bin/
```

On Windows, unpack the `.zip` and put `proxmox-mcp-server.exe` in a folder of your choice.
Use its full path in your client's settings, or add the folder to your `Path`.

The programs aren't signed, so macOS and Windows may warn about a file downloaded with a
browser. To check that this repository built a download, use the
[GitHub CLI](https://cli.github.com):

```bash
gh attestation verify proxmox-mcp-server_linux_amd64.tar.gz --repo Ken501/proxmox-mcp-server
```

## Or build it with Go

```bash
go install github.com/Ken501/proxmox-mcp-server@latest
```

## Next

[Connect your client](../clients.md). For later: [how to update](update.md).
