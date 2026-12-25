# Development

You need Go, and Docker for the tests against Proxmox and Kubernetes. `make help` lists all
commands.

```bash
make build test lint
make test-e2e     # a real Proxmox VE in a throwaway container
make test-chart   # the Helm chart in a throwaway kind cluster
```

`make test-e2e` runs Proxmox VE's packages in a privileged container that only your computer can
reach. It applies the commands from [the setups](../README.md#get-started) and checks that each
token can do what its page says, and no more.

## Layout

| Path | Holds |
| --- | --- |
| `main.go` | Settings and startup |
| `internal/api` | The definition of every API call, its mode, and checks of parameters |
| `internal/proxmox` | The connection to Proxmox |
| `internal/server` | The tools |
| `hack/genapi` | Turns Proxmox's API definition into ours |
| `charts`, `deploy` | Helm chart, Compose file, systemd unit |
| `tools` | Versions of the linter and kind |

## A new Proxmox version

Proxmox publishes its API definition with its documentation. To use the newest:

```bash
make update-api PVE_VERSION=9.4.0
```

This updates `internal/api/schema.json.gz` and the [API reference](reference/api-calls.md). Look
at the new calls in the diff of the reference: they need `admin` mode until
`internal/api/api.go` sorts them into another.

## Dependencies

Dependabot opens pull requests each month for Go modules, the linter and kind, the Docker base
image, and GitHub Actions, and right away for security fixes.
