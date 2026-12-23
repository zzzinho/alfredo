# Deploy to Kubernetes

[한국어](kubernetes.md) | English

[deploy/alfredo](../deploy/alfredo) is a Helm chart that runs the controller and Alfredo in separate pods. Only the controller uses the node's network. The two pods talk over a Unix socket on a small shared volume. There is no prebuilt image, so you build your own.

## Before you start

- A node on the same network as your devices. The controller pod uses the node's network through `hostNetwork`
- A namespace that allows `hostNetwork` pods. The commands below use `alfredo`
- A CNI that enforces NetworkPolicy, such as Calico or Cilium. Other CNIs silently ignore `ingressFrom` below
- A Secret named `alfredo-secret` with the password under the key `ALFREDO_PASSWORD`
- For HTTPS, a Gateway that supports the Gateway API and a DNS record for `host`. Use a Gateway that is not exposed to the internet

## Values

Put your values in a file. [values.yaml](../deploy/alfredo/values.yaml) lists every value, with comments in Korean.

```yaml
# my-values.yaml
image: registry.example.com/alfredo:0.1.0@sha256:...
primaryInterface: eth0
nodeSelector:
  kubernetes.io/hostname: my-node
host: alfredo.example.com
gateway:
  name: my-gateway
  namespace: gateway-system
  sectionName: https
ingressFrom:
  - namespaceSelector:
      matchLabels:
        kubernetes.io/metadata.name: gateway-system
    podSelector:
      matchLabels:
        gateway.networking.k8s.io/gateway-name: my-gateway
```

| Value | Required | Meaning |
|---|---|---|
| `image` | Yes | The address and digest of the image you build and push |
| `primaryInterface` | Yes | The node's network interface on the same network as your devices |
| `ingressFrom` | Yes | The pods that can connect to Alfredo, in the format of a NetworkPolicy `from` list |
| `nodeSelector` | No | The node to run both pods on. Set it if some nodes are on another network, or if your volumes are tied to one node |
| `host`, `gateway` | No | The HTTPS host name for the web UI and the Gateway that handles it. Without `host`, the chart creates no HTTPRoute |
| `storageClassName` | No | The cluster's default StorageClass is used if this is empty |

`ingressFrom` usually selects the pods of your `gateway`. Their labels depend on the Gateway implementation, so check them with `kubectl get pods -A --show-labels`. Pods that are not on the list cannot connect to Alfredo, and Alfredo cannot open any outgoing connection.

The web login persists over HTTPS only. If you leave `host` empty, put another HTTPS proxy in front.

## Deploy or upgrade

Push the image before you apply the chart. Otherwise the pod cannot start because the image does not exist.

1. Build and push the image, then read its digest. Change `linux/amd64` to match your node.

   ```bash
   docker buildx build --platform linux/amd64 --push -t <registry>/alfredo:<version> .
   docker buildx imagetools inspect <registry>/alfredo:<version> | grep -m1 Digest
   ```

2. Set `image` in `my-values.yaml` to `<registry>/alfredo:<version>@<digest>`.
3. Apply the chart. If you use a GitOps tool such as Argo CD, commit the change to your values instead of running this command.

   ```bash
   helm upgrade --install alfredo deploy/alfredo --namespace alfredo -f my-values.yaml
   ```

To change the controller version, set `matterImage`. Back up first, because you cannot go back if the new version changes the storage format.

### Upgrade from chart 0.1.0, which used one pod

1. Add `ingressFrom` to your values first. Without it, the chart does not render and your current installation stays as it is.
2. Apply the chart. The new controller starts after the old pod stops, so expect a few seconds of downtime. The chart keeps your two existing volumes and adds only `alfredo-socket`.

The address `http://<node IP>:18090` no longer exists. Change any tool that uses it to the HTTPS address. To roll back, apply the old chart again.

## Operating notes

- **Back up the volume yourself.** The chart has no backup. If you lose the `alfredo-matter` volume, you have to pair every device again. Save a copy after you add or remove a device. Anyone with this copy can control your devices, so keep it secret.

  ```bash
  (umask 077; kubectl -n alfredo exec deploy/alfredo -c matter -- \
    tar -C /data --exclude=matter.lock --exclude=matter.pid -cf - certificates config ota server-1-fff1 vendors > alfredo-matter.tar)
  ```

- **Do not run two controllers on the same storage.** If you move the controller from another computer, stop it there first. The lock file in the storage does not stop a controller in another pod or on another computer. For the same reason, do not force-delete the controller pod (`kubectl delete --force`).

## What the log shows

Run `kubectl -n alfredo logs deploy/alfredo-app`. The cluster rotates and deletes these logs, so use a log collector if you want to keep them. Messages are in Korean.

| Message | Meaning | When it is written |
|---|---|---|
| `외부 도구 조작` | An external tool sent a command | Every request |
| `외부 도구 조회` | An external tool read devices or state | The first request at once, then a count every hour |
| `외부 도구 인증 실패` | A request had no token or a wrong token | The first failure at once, then a count every minute |
| `웹 로그인 성공`, `웹 로그인 실패` | Web login succeeded or failed | Every success. Failures are counted like the row above |
| `연결 토큰 만들기`, `연결 토큰 지우기` | A token was created or deleted | Every time |
| `기기 등록 시작`, `기기 삭제` | Pairing started, or a device was removed | Every time |

- Tokens appear only by name (`token`) and ID (`token_id`). Token values, passwords, and pairing codes are never written.
- In a grouped line, `repeated` is the number of requests since the previous line, `within` is the period, and the addresses are from the last request.
- `peer` is the address that connected to the server. Behind a Gateway, it is the Gateway's address.
- `forwarded_for_unverified` holds up to three addresses from the end of `X-Forwarded-For`. Proxies append to this header, so earlier addresses are easier to forge. Do not use it to block or allow anyone.
- If you see a command you do not recognize, delete that token in the web UI.
