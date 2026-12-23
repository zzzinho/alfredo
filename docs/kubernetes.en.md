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
| `publicUrl` | No | The address that external tools use from the internet. See [below](#expose-only-the-external-tool-api-to-the-internet) |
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

## Expose only the external tool API to the internet

This setup keeps the web UI and login on your private network and opens only the three paths of the external tool API. The gateway checks each token's signature first, so forged tokens never reach Alfredo. The chart only sets the public address. You create the gateway resources below yourself.

> [!WARNING]
> If you route the whole public host to Alfredo, the login page is on the internet too. Open only the three paths, with `Exact` matches, and do not put the public host in the chart's `host` value.

1. Set `publicUrl: https://alfredo-api.example.com` in your values, add the public gateway's pods to `ingressFrom`, and apply the chart.
2. Read the public key (JWKS) from the startup log. It is not a secret. Copy from `{"keys":` to the end of the line.

   ```bash
   kubectl -n alfredo logs deploy/alfredo-app | grep JWKS
   ```

3. Set up the paths and the token check on your gateway. The example below is for Istio. Put the value from step 2 in `jwks`.
4. Create new tokens in the web UI and give them to your tools. Tokens created before you set the public address have no signature, so the gateway rejects them.

```yaml
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata:
  name: alfredo-public
  namespace: alfredo
spec:
  parentRefs:
    - {name: public-gateway, namespace: istio-system, sectionName: https}
  hostnames: [alfredo-api.example.com]
  rules:
    - matches:
        - {method: GET, path: {type: Exact, value: /api/integrations/devices}}
        - {method: GET, path: {type: Exact, value: /api/integrations/state}}
        - {method: POST, path: {type: Exact, value: /api/integrations/command}}
      backendRefs:
        - {name: alfredo, port: 80}
---
apiVersion: security.istio.io/v1
kind: RequestAuthentication
metadata:
  name: alfredo-public
  namespace: istio-system
spec:
  targetRefs:
    - {group: gateway.networking.k8s.io, kind: Gateway, name: public-gateway}
  jwtRules:
    - issuer: alfredo
      audiences: [alfredo-api.example.com]
      fromHeaders:
        - name: X-Alfredo-Token
      forwardOriginalToken: true
      jwks: '{"keys":[...]}'
---
apiVersion: security.istio.io/v1
kind: AuthorizationPolicy
metadata:
  name: alfredo-public
  namespace: istio-system
spec:
  targetRefs:
    - {group: gateway.networking.k8s.io, kind: Gateway, name: public-gateway}
  action: DENY
  rules:
    - from:
        - source:
            notRequestPrincipals: ["alfredo/*"]
      to:
        - operation:
            hosts: ["alfredo-api.example.com*"]
    - to:
        - operation:
            hosts: ["alfredo-api.example.com*"]
            notPaths:
              - /api/integrations/devices
              - /api/integrations/state
              - /api/integrations/command
```

- The gateway must check the signature, `iss` (`alfredo`), and `aud` (the public host) of `X-Alfredo-Token`.
- `RequestAuthentication` alone lets requests without a token through. You need the `AuthorizationPolicy` too.
- The second rule blocks every other path even if someone widens the route by mistake. The `*` at the end of `hosts` also covers a Host with `:443` or a trailing dot.
- Without `forwardOriginalToken: true`, Istio removes the header after the check and every request gets 401.

Then check from a network outside your home. `/` and `/api/login` must return 404 or 403, and `/api/integrations/devices` without a token must return 403.

### Delete a token

Open **설정** (Settings) in the web UI and press **폐기** (Revoke). Alfredo rejects the token with 401 at once, and the gateway needs no change. Tokens do not expire, so delete the ones you no longer use.

### Replace the signing key

The private key is `signing-key.json` on the `alfredo-data` volume. If it leaks, forged tokens pass the gateway. Alfredo still rejects them, but you lose the first check, so replace the key.

1. Delete the key file and restart. The image has no shell, so use a temporary container.

   ```bash
   pod=$(kubectl -n alfredo get pod -l app.kubernetes.io/name=alfredo-app -o name)
   kubectl -n alfredo debug -it "$pod" --image=busybox --target=alfredo -- rm /proc/1/root/data/signing-key.json
   kubectl -n alfredo rollout restart deploy/alfredo-app
   ```

2. Put the new JWKS from the log on the gateway. From then on, the public address rejects every token created earlier.
3. Create a new token for each tool in the web UI and delete the old ones.

If the key has not leaked, you can avoid downtime. Keep both the old and the new key in the `keys` array until step 3 is done, then remove the old one. If you change the public host, `aud` changes too, so you have to create new tokens.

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
| `외부 도구 요청 제한` | A token sent too many requests and got 429 | The first request at once, then a count every minute |
| `웹 로그인 성공`, `웹 로그인 실패` | Web login succeeded or failed | Every success. Failures are counted like the row above |
| `연결 토큰 만들기`, `연결 토큰 지우기` | A token was created or deleted | Every time |
| `기기 등록 시작`, `기기 삭제` | Pairing started, or a device was removed | Every time |

- Tokens appear only by name (`token`) and ID (`token_id`). Token values, passwords, and pairing codes are never written.
- In a grouped line, `repeated` is the number of requests since the previous line, `within` is the period, and the addresses are from the last request.
- `peer` is the address that connected to the server. Behind a Gateway, it is the Gateway's address.
- `forwarded_for_unverified` holds up to three addresses from the end of `X-Forwarded-For`. Proxies append to this header, so earlier addresses are easier to forge. Do not use it to block or allow anyone.
- If you see a command you do not recognize, delete that token in the web UI.
