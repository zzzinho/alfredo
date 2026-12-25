# Deploy to Kubernetes

[한국어](kubernetes.md) | English

[deploy/alfredo](../deploy/alfredo) is a Helm chart that runs the controller and Alfredo in separate pods. Only the controller uses the node's network. The two pods talk over a Unix socket on a small shared volume. There is no prebuilt image, so you build your own.

## Before you start

- A node on the same network as your devices. The controller pod uses the node's network through `hostNetwork`
- A namespace that allows `hostNetwork` pods. The commands below use `alfredo`
- A CNI that enforces NetworkPolicy, such as Calico or Cilium. Other CNIs silently ignore `ingressFrom` below
- A Secret named `alfredo-secret` with the password under the key `ALFREDO_PASSWORD`. Postgres needs [more keys](#create-the-two-secrets)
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
| `replicas` | No | The number of apps. The default is 1. With files, only 0 and 1 are allowed, and the chart does not render with any other number |
| `database.secretName` | No | The Secret with the Postgres connection. If it is empty, state is stored in files on the `alfredo-data` volume. See [below](#run-several-apps-on-postgres) |
| `database.egressTo` | With Postgres | The pods or address of your Postgres, in the format of a NetworkPolicy `to` list |
| `database.port` | No | The port that the Postgres pod listens on. The default is 5432 |
| `database.dnsTo`, `database.hostAliases` | No | The cluster DNS that looks up the Postgres name, and names with IP addresses to use without DNS. The default of `dnsTo` is `k8s-app: kube-dns` in `kube-system` |
| `storageClassName` | No | The cluster's default StorageClass is used if this is empty |

`ingressFrom` usually selects the pods of your `gateway`. Their labels depend on the Gateway implementation, so check them with `kubectl get pods -A --show-labels`. Pods that are not on the list cannot connect to Alfredo, and Alfredo cannot open any outgoing connection. With Postgres, it can connect only to Postgres and the cluster DNS.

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

## Run several apps on Postgres

This optional setup stores Alfredo's state in Postgres instead of files. You can run two or more app pods, and a deployment stops an old app only after a new one is ready. All app pods run on the same node as the controller, so they all stop if that node goes down. The [design document](design/01-state-in-postgres.md) (Korean) explains the reasons.

If you already run Alfredo with files, read [Move from files](#move-from-files) before you change any values.

You need:

- Kubernetes 1.30 or later
- A Postgres server that the apps can connect to directly. Alfredo is tested with version 16. PgBouncer in transaction mode does not work, because it drops the notifications between apps
- A Postgres server certificate that contains the host name you connect to, and the `ca.crt` of the CA that issued it. The app checks both the certificate and the name (`verify-full`)

### Create the database and account

1. Create a new folder and a password for the account. Run all the commands below in this folder.

   ```bash
   umask 077
   mkdir alfredo-keys && cd alfredo-keys
   openssl rand -hex 24 | tr -d '\n' > db-password
   ```

2. Connect with `psql` as an administrator and run these commands. When `\password` asks, enter the content of `db-password`.

   ```sql
   CREATE ROLE alfredo LOGIN CONNECTION LIMIT 24;
   \password alfredo
   CREATE DATABASE alfredo OWNER alfredo;
   REVOKE ALL ON DATABASE alfredo FROM PUBLIC;
   ```

Set `CONNECTION LIMIT` to at least `number of apps × 12`. One app uses up to 6 connections, and old and new apps overlap during a deployment. The app creates its own tables when it starts.

Anyone who can write to this database can bring back a deleted token, or change names so that a different device responds. Use a dedicated account, and treat write access like permission to control your devices.

### Create the two Secrets

| Secret | Key | Content |
|---|---|---|
| `alfredo-secret` | `ALFREDO_PASSWORD` | Password for the web UI |
| | `ALFREDO_STORE_KEY` | The store key. Alfredo uses it so that Postgres never holds tokens, logins, or pairing codes in their original form |
| | `signing-key.json` | The token signing key. Needed only with `publicUrl` |
| `alfredo-postgres` (any name) | `ALFREDO_DATABASE_URL` | The connection address |
| | `ca.crt` | The CA that verifies the Postgres certificate |

1. Create the store key and the signing key. If the image is for a different platform than this computer, stay in this folder and use `go -C <repository folder> run ./cmd/alfredo` instead of `docker run --rm "$image"`.

   ```bash
   image=<registry>/alfredo:<version>
   docker run --rm "$image" keygen store | tr -d '\n' > store-key
   docker run --rm "$image" keygen signing > signing-key.json
   ```

2. Add both keys to `alfredo-secret`, which already has `ALFREDO_PASSWORD`. Leave out the `signing-key.json` line if you do not use `publicUrl`.

   ```bash
   kubectl create secret generic alfredo-secret --dry-run=client -o yaml \
     --from-file=signing-key.json \
     --from-file=ALFREDO_STORE_KEY=store-key > keys.yaml
   kubectl -n alfredo patch secret alfredo-secret --patch-file=keys.yaml
   ```

3. Copy the `ca.crt` of your Postgres into this folder and create the connection Secret. Replace `postgres.example.com:5432` with the address of your Postgres. Keep everything from `sslmode` on as it is.

   ```bash
   printf 'postgres://alfredo:%s@postgres.example.com:5432/alfredo?sslmode=verify-full&sslrootcert=/etc/alfredo/postgres/ca.crt' \
     "$(cat db-password)" > database-url
   kubectl -n alfredo create secret generic alfredo-postgres \
     --from-file=ALFREDO_DATABASE_URL=database-url --from-file=ca.crt
   ```

4. Keep a copy of `store-key` in a safe place, such as a password manager, and delete the folder.

The app does not start if a key it needs is missing. It reads the Secrets only when it starts, so run `kubectl -n alfredo rollout restart deploy/alfredo-app` after you change one.

### Set the values and check

1. Add these values to `my-values.yaml` and [apply the chart](#deploy-or-upgrade).

   ```yaml
   replicas: 2
   database:
     secretName: alfredo-postgres
     egressTo:
       - namespaceSelector:
           matchLabels:
             kubernetes.io/metadata.name: postgres
         podSelector:
           matchLabels:
             app.kubernetes.io/name: postgres
   ```

   - `egressTo` uses the format of a NetworkPolicy `to` list. For a Postgres outside the cluster, use its address, such as `- ipBlock: {cidr: 192.0.2.10/32}`.
   - Add `port` if the Postgres pod does not listen on 5432. This port can differ from the port of the Service.
   - Change `dnsTo` if your cluster DNS is not `k8s-app: kube-dns` in `kube-system`. To keep DNS closed, set `dnsTo: []` and put the name and fixed IP address of your Postgres in `hostAliases`.
   - `egressTo`, `port`, and `dnsTo` also apply to running apps right away. After a wrong change, open connections can keep working, so the mistake may show only when they close later. To move Postgres, allow the old and new addresses together and remove the old one after the deployment finishes.
2. Check that the deployment finishes. An app becomes `READY` after it connects to Postgres and the controller. It waits for the controller for 30 seconds at most.

   ```bash
   kubectl -n alfredo rollout status deploy/alfredo-app --timeout=2m
   kubectl -n alfredo get pods -l app.kubernetes.io/name=alfredo-app
   ```

3. If it does not finish, find the reason. A missing Secret or key is in the `Events` of the first command. A wrong value is in the log that the second command prints. The old apps keep running while the connection details or keys are wrong.

   ```bash
   kubectl -n alfredo describe pod -l app.kubernetes.io/name=alfredo-app
   kubectl -n alfredo logs -l app.kubernetes.io/name=alfredo-app --tail=-1 --prefix | grep -v ' INFO '
   ```

4. Create a token in the web UI and [request the device list](integrations.md#세-가지-요청) several times. Then delete the token and check that every request gets 401.

### Move from files

There is no tool that moves the data for you. Your devices stay paired, because the pairing is stored in the controller. You enter the device names again and create new tokens. Alfredo is down once while you switch.

> [!WARNING]
> If you switch without scaling to 0 first, an old app that uses files and a new app that uses Postgres run at the same time, and their state diverges. Do not skip step 3.

1. Apply the new version of the image and chart first, still with files. Then prepare the [database](#create-the-database-and-account) and the [Secrets](#create-the-two-secrets) as described above. If you already use `publicUrl`, copy your current signing key instead of running `keygen signing`. With the same key, the gateway needs no change. The `sleep 10` gives the temporary container time to start.

   ```bash
   pod=$(kubectl -n alfredo get pod -l app.kubernetes.io/name=alfredo-app -o name)
   kubectl -n alfredo debug "$pod" --image=busybox --target=alfredo -c copy-key -- sleep 300
   sleep 10
   kubectl -n alfredo exec "$pod" -c copy-key -- cat /proc/1/root/data/signing-key.json > signing-key.json
   ```

2. In the web UI, write down the device names and revoke **every** token. Any token you leave works again if you go back to files.
3. Set `replicas: 0` in `my-values.yaml`, apply the chart, and wait until every app has stopped.

   ```bash
   kubectl -n alfredo wait --for=delete pod -l app.kubernetes.io/name=alfredo-app --timeout=60s
   ```

4. Apply `database` and the number of apps from [Set the values and check](#set-the-values-and-check), and check that the deployment finishes.
5. Log in to the web UI and enter the device names. Create tokens only after that. If a tool connects while the names are wrong, it can control the wrong device.
6. Put a new token in each tool.

### Go back to files

The `alfredo-data` volume stays while you use Postgres. When you go back, the names are the ones from before the move, and you create new tokens.

1. In the web UI, revoke **every** token. Any token you leave works again if you later move back to the same Postgres.
2. Apply `replicas: 0` and wait until every app has stopped, with the same command as above.
3. Remove `database` from your values, set `replicas: 1`, and apply the chart.
4. Check in the web UI that the names match the real devices.
5. If you use `publicUrl`, check that the JWKS in the log matches the one on the gateway. The app uses the signing key on the volume again, not the one in the Secret, so they differ if you replaced the key in the meantime. If you replaced it because it leaked, [replace](#replace-the-signing-key) the key on the volume too.
6. Create a new token for each tool.

## Expose only the external tool API to the internet

This setup keeps the web UI and login on your private network and opens only the three paths of the external tool API. The gateway checks each token's signature first, so forged tokens never reach Alfredo. The chart only sets the public address. You create the gateway resources below yourself.

> [!WARNING]
> If you route the whole public host to Alfredo, the login page is on the internet too. Open only the three paths, with `Exact` matches, and do not put the public host in the chart's `host` value.

1. Set `publicUrl: https://alfredo-api.example.com` in your values, add the public gateway's pods to `ingressFrom`, and apply the chart. With Postgres, first add [`signing-key.json`](#create-the-two-secrets) to `alfredo-secret`.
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

The private key is `signing-key.json`. It is on the `alfredo-data` volume if you use files, and in `alfredo-secret` if you use Postgres. If it leaks, forged tokens pass the gateway. Alfredo still rejects them, but you lose the first check, so replace the key.

1. Replace the key. **With files**, delete the key file and restart. The image has no shell, so use a temporary container.

   ```bash
   pod=$(kubectl -n alfredo get pod -l app.kubernetes.io/name=alfredo-app -o name)
   kubectl -n alfredo debug -it "$pod" --image=busybox --target=alfredo -- rm /proc/1/root/data/signing-key.json
   kubectl -n alfredo rollout restart deploy/alfredo-app
   ```

   **With Postgres**, put a new key in the Secret and restart. [Create the two Secrets](#create-the-two-secrets) explains `image` and its platform. Some apps still sign with the old key until the rollout finishes, so wait for it before the next step.

   ```bash
   docker run --rm "$image" keygen signing > signing-key.json
   kubectl create secret generic alfredo-secret --dry-run=client -o yaml \
     --from-file=signing-key.json > keys.yaml
   kubectl -n alfredo patch secret alfredo-secret --patch-file=keys.yaml
   kubectl -n alfredo rollout restart deploy/alfredo-app
   kubectl -n alfredo rollout status deploy/alfredo-app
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

### With Postgres

- **If Postgres stops, control stops too.** Alfredo cannot check tokens or logins, so external tools and the web UI all [get 503](API.md#저장소에-물어볼-수-없을-때). Wall switches and the device makers' apps keep working. Alfredo reconnects by itself when Postgres is back. An app that starts while Postgres is down does not become ready, so if every app restarts, connections fail instead of getting 503.
- **Restoring an old backup brings deleted tokens back.** Check the token list in the web UI after you restore a backup or fail over to an asynchronous replica. Back up Postgres separately from `alfredo-matter`.
- **If you lose the store key, you have to create every token again.** With a new `ALFREDO_STORE_KEY`, all earlier tokens and logins stop working. Delete the old tokens that remain in the list and create new ones.
- **Check the connection limit before you add apps.** The account needs at least `number of apps × 12`. Change it with a command such as `ALTER ROLE alfredo CONNECTION LIMIT 36;`.
- **The `alfredo-data` volume stays.** Alfredo does not use it, but the chart keeps it so that you can [go back to files](#go-back-to-files). If you start with Postgres, no pod uses the volume, so it can stay `Pending`. In that case, `helm` with `--wait` fails.

## What the log shows

Run `kubectl -n alfredo logs deploy/alfredo-app`. Each app writes its own log, so with several apps use `kubectl -n alfredo logs -l app.kubernetes.io/name=alfredo-app --tail=-1 --prefix`. The cluster rotates and deletes these logs, so use a log collector if you want to keep them. Messages are in Korean.

| Message | Meaning | When it is written |
|---|---|---|
| `외부 도구 조작` | An external tool sent a command | Every request |
| `외부 도구 조회` | An external tool read devices or state | The first request at once, then a count every hour |
| `외부 도구 인증 실패` | A request had no token or a wrong token | The first failure at once, then a count every minute |
| `외부 도구 요청 제한` | A token sent too many requests and got 429 | The first request at once, then a count every minute |
| `웹 로그인 성공`, `웹 로그인 실패` | Web login succeeded or failed | Every success. Failures are counted like the row above |
| `연결 토큰 만들기`, `연결 토큰 지우기` | A token was created or deleted | Every time |
| `기기 등록 시작`, `기기 삭제` | Pairing started, or a device was removed | Every time |
| `저장소 연결 실패` | Alfredo could not reach Postgres and answered 503 | The first failure at once, then one line with a count every minute for each path |
| `Postgres 에 연결했습니다`, `Postgres 에 연결할 수 없습니다…` | Alfredo connected to Postgres, or could not. `reason` says why | Each time it connects, and each time the reason changes |
| `이름과 등록 기록을 저장소와 맞추지 못함…` | Alfredo could not read or save names and pairing records. It retries by itself | Every failure. One or two right after an app starts are normal |

- Tokens appear only by name (`token`) and ID (`token_id`). Token values, passwords, and pairing codes are never written.
- In a grouped line, `repeated` is the number of requests since the previous line, `within` is the period, and the addresses are from the last request.
- `peer` is the address that connected to the server. Behind a Gateway, it is the Gateway's address.
- `forwarded_for_unverified` holds up to three addresses from the end of `X-Forwarded-For`. Proxies append to this header, so earlier addresses are easier to forge. Do not use it to block or allow anyone.
- If you see a command you do not recognize, delete that token in the web UI.
