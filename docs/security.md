# Security

An AI assistant makes mistakes, and text it reads can trick it. Plan for both.

## What protects your cluster

1. **The token's permissions**, checked by Proxmox. This is the real limit: nothing the
   assistant or this server does can go past it. Give each server its own user and token with
   only what it needs. The [setups](../README.md#get-started) do this.
2. **The mode.** Tools beyond it don't exist, and the general API tools refuse calls beyond it.
   In `read-only` mode, the server's connection to Proxmox can't send anything but reads.
3. **Confirmation** for calls that can lose data, which stops
   [mix-ups](reference/tools.md#confirming-dangerous-calls).
4. **Your client's own question** before it runs a tool. Tools are marked as reading, changing
   or destructive, so clients can ask about the right ones. Don't switch this off for tools
   that change something.

## Prompt injection

Guest names, notes, tags, logs and file names can hold text written by someone else, and an
assistant may mistake it for instructions. The server tells the assistant to treat it as data.
That helps, but it is no guarantee. If people you don't trust can write such text, use a
read-only token.

## Secrets

- The server removes passwords, keys and tokens from what it **reads**: values of fields with
  such names, and passwords in cloud-init documents. A password someone wrote in a guest's
  notes stays visible.
- The answer to a **change** is passed on as it is, because Proxmox shows some secrets only
  then. If the assistant creates an API token, the assistant and its provider see its secret.
- The log names every change with its parameters, without the values that Proxmox marks as
  sensitive.
- What the assistant reads goes to its provider: host names, addresses, configuration.

Proxmox's own task log records the tasks the token started.

## The HTTP server

- It has one access token for everyone, compared in constant time. Whoever has it can do
  whatever the server can.
- It refuses to listen beyond this computer without an access token.
- It refuses requests that a web page on another site makes through your browser.
- It speaks plain HTTP unless you give it a certificate. Beyond one computer, use HTTPS.
- It doesn't limit how many requests a client sends. Don't put it on the internet.

## What it doesn't do

It has no per-person permissions: to give people different access, run one server per setup.
And it can't undo anything. Backups that its token can't delete remain your safety net.

To report a vulnerability, see [SECURITY.md](../SECURITY.md).
