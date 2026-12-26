# Install on Kubernetes with Helm

One shared server for your team. It needs no access to the Kubernetes API, and its pod meets
the `restricted` Pod Security Standard.

## 1. Create the Secrets

The chart uses Secrets that you create, so no credential ends up in your values:

```bash
kubectl create namespace proxmox-mcp

kubectl -n proxmox-mcp create secret generic proxmox \
  --from-literal=tokenID='mcp-readonly@pve!mcp' \
  --from-literal=tokenSecret='<secret>'

kubectl -n proxmox-mcp create secret generic proxmox-mcp-access \
  --from-literal=token="$(openssl rand -hex 32)"
```

The first holds the token from your [setup](../../README.md#get-started). The second is the
access token that AI clients must send.

If Proxmox uses its own CA, which is the default, add its certificate, from
`/etc/pve/pve-root-ca.pem` on any node:

```bash
kubectl -n proxmox-mcp create configmap proxmox-ca --from-file=ca.crt=pve-root-ca.pem
```

## 2. Install the chart

```bash
helm install proxmox-mcp oci://ghcr.io/ken501/charts/proxmox-mcp-server \
  --namespace proxmox-mcp \
  --set proxmox.url=https://pve.example.com:8006 \
  --set proxmox.existingSecret=proxmox \
  --set proxmox.caConfigMap=proxmox-ca \
  --set auth.existingSecret=proxmox-mcp-access \
  --set mode=read-only
```

## 3. Reach it

From your computer, for a quick try:

```bash
kubectl -n proxmox-mcp port-forward svc/proxmox-mcp-proxmox-mcp-server 8000:8000
```

and connect to `http://127.0.0.1:8000/mcp`. For lasting access, turn on the Ingress:

```yaml
ingress:
  enabled: true
  className: nginx
  host: mcp.example.com
  tls:
    secretName: mcp-example-com-tls
```

Clients then connect to `https://mcp.example.com/mcp`. Read the access token with:

```bash
kubectl -n proxmox-mcp get secret proxmox-mcp-access -o jsonpath='{.data.token}' | base64 -d
```

## Values

| Value | Default | Meaning |
| --- | --- | --- |
| `mode` | `read-only` | [What the server may do](../configuration.md#modes) |
| `apiTools` | `[]` | Also add [one tool per API call](../configuration.md#one-tool-per-api-call) for these groups |
| `logLevel` | `info` | `debug`, `info`, `warn` or `error` |
| `proxmox.url` | | URL of the Proxmox API. Required |
| `proxmox.existingSecret` | | Secret with `tokenID` and `tokenSecret`. Required |
| `proxmox.caConfigMap` | | ConfigMap with the CA in `ca.crt` |
| `proxmox.insecureSkipVerify` | `false` | Don't check Proxmox's certificate |
| `auth.existingSecret` | | Secret with the access token in `token`, at least 32 characters. Required |
| `replicaCount` | `1` | The server keeps no state, so any number works |
| `image.repository`, `.tag`, `.pullPolicy` | the release's image | |
| `service.type`, `.port`, `.annotations` | `ClusterIP`, `8000` | |
| `ingress.enabled`, `.className`, `.annotations`, `.host` | `false` | |
| `ingress.tls.enabled`, `.secretName` | `true` | An empty name uses the controller's default certificate |
| `podSecurityContext`, `securityContext` | restricted, UID 65532 | Set the IDs to `null` on OpenShift |
| `resources` | 10m CPU, 32Mi to 256Mi memory | |
| `imagePullSecrets`, `podAnnotations`, `podLabels`, `priorityClassName`, `nodeSelector`, `tolerations`, `affinity`, `nameOverride`, `fullnameOverride` | empty | |

The server reads the Secrets when it starts. After changing one, restart it:
`kubectl -n proxmox-mcp rollout restart deployment`.

## With Argo CD

```yaml
apiVersion: argoproj.io/v1alpha1
kind: Application
metadata:
  name: proxmox-mcp
  namespace: argocd
spec:
  project: default
  source:
    repoURL: ghcr.io/ken501/charts
    chart: proxmox-mcp-server
    targetRevision: 0.1.0
    helm:
      valuesObject:
        proxmox:
          url: https://pve.example.com:8006
          existingSecret: proxmox
          caConfigMap: proxmox-ca
        auth:
          existingSecret: proxmox-mcp-access
  destination:
    server: https://kubernetes.default.svc
    namespace: proxmox-mcp
```

## Next

[Connect your client](../clients.md#a-shared-server). For later: [how to update](update.md).
