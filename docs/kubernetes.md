# 쿠버네티스에 배포하기

한국어 | [English](kubernetes.en.md)

[deploy/alfredo](../deploy/alfredo)는 컨트롤러와 Alfredo를 각각의 파드로 올리는 Helm 차트. 컨트롤러만 노드의 네트워크를 쓰고, 두 파드는 작은 볼륨에 둔 유닉스 소켓으로 연결. 미리 빌드한 이미지가 없으므로 이미지를 직접 빌드해 사용.

## 준비

- 기기와 같은 네트워크에 연결된 노드. 컨트롤러 파드가 `hostNetwork`로 노드의 네트워크를 그대로 사용
- `hostNetwork` 파드를 허용하는 네임스페이스. 아래 명령은 `alfredo` 기준
- NetworkPolicy를 적용하는 CNI(Calico, Cilium 등). 적용하지 않는 CNI에서는 아래 `ingressFrom`이 효과 없이 무시됨
- 비밀번호를 담은 Secret. 이름은 `alfredo-secret`, 키는 `ALFREDO_PASSWORD`. Postgres를 쓰면 [키 추가](#secret-두-개-만들기) 필요
- HTTPS로 열려면 Gateway API를 지원하는 Gateway와 `host`를 가리키는 DNS. 인터넷에 공개하지 않는 Gateway 사용

## 설정 값

자기 값을 담은 파일을 만들어 사용. 전체 목록과 설명은 [values.yaml](../deploy/alfredo/values.yaml) 참고.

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

| 값 | 필수 | 뜻 |
|---|---|---|
| `image` | 필수 | 직접 빌드해 올린 이미지의 주소와 digest |
| `primaryInterface` | 필수 | 기기와 같은 네트워크에 붙은 노드의 인터페이스 이름 |
| `ingressFrom` | 필수 | Alfredo에 접속할 수 있는 파드. NetworkPolicy의 `from` 형식 |
| `nodeSelector` | 선택 | 두 파드를 올릴 노드. 다른 네트워크의 노드가 섞여 있거나 볼륨이 노드에 묶이면 필요 |
| `host`, `gateway` | 선택 | 웹 화면을 열 HTTPS 호스트 이름과 이를 처리하는 Gateway. `host`를 비우면 HTTPRoute를 만들지 않음 |
| `publicUrl` | 선택 | 외부 도구가 인터넷에서 쓰는 주소. [아래 설명](#외부-도구-api만-인터넷에-열기) 참고 |
| `replicas` | 선택 | 앱의 수. 기본값 1. 파일 저장이면 0이나 1만 가능하고, 다른 수는 렌더링 실패 |
| `database.secretName` | 선택 | Postgres 접속 정보를 담은 Secret. 비우면 `alfredo-data` 볼륨의 파일에 저장. [아래 설명](#postgres로-앱-여러-개-띄우기) 참고 |
| `database.egressTo` | Postgres를 쓰면 필수 | Postgres의 파드나 주소. NetworkPolicy의 `to` 형식 |
| `database.port` | 선택 | Postgres 파드가 여는 포트. 기본값 5432 |
| `database.dnsTo`, `database.hostAliases` | 선택 | Postgres의 이름을 찾을 클러스터 DNS와, DNS 없이 쓸 이름과 IP. `dnsTo`의 기본값은 `kube-system`의 `k8s-app: kube-dns` |
| `storageClassName` | 선택 | 비우면 클러스터의 기본 StorageClass 사용 |

`ingressFrom`에는 보통 `gateway`의 파드를 지정. 라벨은 Gateway 구현마다 다르므로 `kubectl get pods -A --show-labels`로 확인. 목록에 없는 파드는 Alfredo에 접속 불가이고, Alfredo에서 나가는 연결은 모두 차단. Postgres를 쓰면 Postgres와 클러스터 DNS로 나가는 연결만 허용.

웹 로그인은 HTTPS에서만 유지. `host`를 비웠다면 HTTPS를 처리하는 다른 프록시 필요.

## 배포와 버전 올리기

이미지를 먼저, 차트를 나중에 반영하는 순서. 반대로 하면 이미지가 없어 파드 시작 불가.

1. 이미지를 빌드해 올리고 digest 확인. `linux/amd64`는 노드의 플랫폼에 맞게 변경

   ```bash
   docker buildx build --platform linux/amd64 --push -t <레지스트리>/alfredo:<버전> .
   docker buildx imagetools inspect <레지스트리>/alfredo:<버전> | grep -m1 Digest
   ```

2. `my-values.yaml`의 `image`를 `<레지스트리>/alfredo:<버전>@<digest>`로 변경
3. 차트 반영. Argo CD 같은 GitOps 도구를 쓰면 이 명령 대신 값 변경을 저장소에 반영

   ```bash
   helm upgrade --install alfredo deploy/alfredo --namespace alfredo -f my-values.yaml
   ```

컨트롤러 버전은 `matterImage` 값으로 변경. 새 버전이 저장소 형식을 바꾸면 되돌릴 수 없으므로 백업 먼저 필요.

### 파드 하나로 돌던 0.1.0 차트에서 올리기

1. `ingressFrom`을 값에 먼저 추가. 없으면 렌더링이 실패하고 기존 설치는 그대로 유지
2. 차트 반영. 옛 파드가 끝난 뒤 새 컨트롤러가 뜨므로 그동안 수 초 끊김. 기존 볼륨 두 개는 그대로 사용하고 `alfredo-socket` 볼륨만 새로 생성

`http://<노드 IP>:18090` 주소는 사라지므로, 이 주소를 쓰던 도구는 HTTPS 주소로 변경. 되돌릴 때는 옛 차트를 다시 반영.

## Postgres로 앱 여러 개 띄우기

앱의 상태를 파일 대신 Postgres에 저장하는 선택 구성. 앱을 둘 이상 띄울 수 있고, 배포할 때 새 앱이 준비된 뒤 옛 앱을 종료. 앱은 모두 컨트롤러와 같은 노드에서 실행되므로 그 노드가 꺼지면 함께 중단. 이렇게 설계한 이유는 [설계 문서](design/01-state-in-postgres.md) 참고.

이미 파일로 운영 중이면 값을 바꾸기 전에 [파일에서 옮기기](#파일에서-옮기기) 먼저 참고.

준비물은 다음과 같음.

- 쿠버네티스 1.30 이상
- 앱이 직접 접속할 수 있는 Postgres. 16에서 시험. transaction 방식의 PgBouncer를 거치면 앱 사이의 알림이 오지 않아 사용 불가
- 접속할 호스트 이름이 들어 있는 Postgres 서버 인증서와, 그 인증서를 발급한 CA의 `ca.crt`. 앱은 인증서와 이름을 모두 확인(`verify-full`)

### 데이터베이스와 계정 만들기

1. 새 폴더를 만들고 계정의 비밀번호 생성. 아래 명령은 모두 이 폴더에서 실행

   ```bash
   umask 077
   mkdir alfredo-keys && cd alfredo-keys
   openssl rand -hex 24 | tr -d '\n' > db-password
   ```

2. `psql`에 관리자로 접속해 실행. `\password`가 물으면 `db-password`의 내용 입력

   ```sql
   CREATE ROLE alfredo LOGIN CONNECTION LIMIT 24;
   \password alfredo
   CREATE DATABASE alfredo OWNER alfredo;
   REVOKE ALL ON DATABASE alfredo FROM PUBLIC;
   ```

`CONNECTION LIMIT`은 `앱 수 × 12` 이상으로 지정. 앱 하나가 연결을 6개까지 쓰고, 배포하는 동안 새 앱과 옛 앱이 겹치기 때문. 표는 앱이 시작할 때 직접 생성.

이 데이터베이스에 쓸 수 있으면 지운 토큰을 되살리거나 이름을 바꿔 다른 기기를 움직일 수 있음. 전용 계정만 사용하고 쓰기 권한은 기기 조작 권한처럼 취급.

### Secret 두 개 만들기

| Secret | 키 | 내용 |
|---|---|---|
| `alfredo-secret` | `ALFREDO_PASSWORD` | 웹 화면의 비밀번호 |
| | `ALFREDO_STORE_KEY` | 저장 키. 토큰, 로그인, 페어링 코드를 Postgres에 원문 대신 남기는 데 사용 |
| | `signing-key.json` | 토큰 서명 키. `publicUrl`을 쓸 때만 필요 |
| `alfredo-postgres` (이름은 자유) | `ALFREDO_DATABASE_URL` | 접속 주소 |
| | `ca.crt` | Postgres 인증서를 확인할 CA |

1. 저장 키와 서명 키 생성. 이미지의 플랫폼이 이 컴퓨터와 다르면 폴더를 옮기지 말고 `docker run --rm "$image"` 대신 `go -C <저장소 폴더> run ./cmd/alfredo` 사용

   ```bash
   image=<레지스트리>/alfredo:<버전>
   docker run --rm "$image" keygen store | tr -d '\n' > store-key
   docker run --rm "$image" keygen signing > signing-key.json
   ```

2. `ALFREDO_PASSWORD`가 이미 있는 `alfredo-secret`에 두 키 추가. `publicUrl`을 쓰지 않으면 `signing-key.json` 줄 생략

   ```bash
   kubectl create secret generic alfredo-secret --dry-run=client -o yaml \
     --from-file=signing-key.json \
     --from-file=ALFREDO_STORE_KEY=store-key > keys.yaml
   kubectl -n alfredo patch secret alfredo-secret --patch-file=keys.yaml
   ```

3. Postgres의 `ca.crt`를 이 폴더에 복사하고 접속 정보 Secret 생성. `postgres.example.com:5432`는 Postgres의 주소로 변경하고, `sslmode`부터는 그대로 사용

   ```bash
   printf 'postgres://alfredo:%s@postgres.example.com:5432/alfredo?sslmode=verify-full&sslrootcert=/etc/alfredo/postgres/ca.crt' \
     "$(cat db-password)" > database-url
   kubectl -n alfredo create secret generic alfredo-postgres \
     --from-file=ALFREDO_DATABASE_URL=database-url --from-file=ca.crt
   ```

4. `store-key`의 사본을 비밀번호 관리자처럼 안전한 곳에 보관하고 폴더 삭제

필요한 키가 하나라도 없으면 앱 시작 불가. 앱은 시작할 때만 Secret을 읽으므로, 나중에 값을 바꾸면 `kubectl -n alfredo rollout restart deploy/alfredo-app` 필요.

### 값을 넣고 확인하기

1. `my-values.yaml`에 추가하고 [차트 반영](#배포와-버전-올리기)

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

   - `egressTo`는 NetworkPolicy의 `to` 형식. 클러스터 밖의 Postgres는 `- ipBlock: {cidr: 192.0.2.10/32}`처럼 주소로 지정
   - Postgres 파드가 여는 포트가 5432가 아니면 `port` 추가. Service의 포트와 다를 수 있음
   - 클러스터의 DNS가 `kube-system`의 `k8s-app: kube-dns`가 아니면 `dnsTo` 변경. DNS를 열지 않으려면 `dnsTo: []`로 두고 `hostAliases`에 Postgres의 이름과 고정 IP 지정
   - `egressTo`, `port`, `dnsTo`는 돌고 있는 앱에도 바로 적용. 틀린 값으로 바꿔도 열린 연결은 유지되다가 나중에 끊긴 뒤에야 드러날 수 있음. Postgres를 옮길 때는 옛 주소와 새 주소를 함께 열어 두고, 배포가 끝난 뒤 옛 주소 제거
2. 배포가 끝나는지 확인. 앱은 Postgres와 컨트롤러에 연결된 뒤에 준비 완료(`READY`)로 바뀌고, 컨트롤러는 30초까지만 대기

   ```bash
   kubectl -n alfredo rollout status deploy/alfredo-app --timeout=2m
   kubectl -n alfredo get pods -l app.kubernetes.io/name=alfredo-app
   ```

3. 끝나지 않으면 이유 확인. Secret이나 키가 없으면 첫 번째 명령의 `Events`에, 값이 틀리면 두 번째 명령의 로그에 표시. 접속 정보나 키가 틀린 동안에도 옛 앱은 계속 동작

   ```bash
   kubectl -n alfredo describe pod -l app.kubernetes.io/name=alfredo-app
   kubectl -n alfredo logs -l app.kubernetes.io/name=alfredo-app --tail=-1 --prefix | grep -v ' INFO '
   ```

4. 웹 화면에서 토큰을 만들어 [기기 목록 요청](integrations.md#세-가지-요청)을 여러 번 보내고, 토큰을 지운 뒤 모두 401인지 확인

### 파일에서 옮기기

자동으로 옮기는 도구는 없음. 기기 등록은 컨트롤러에 있어 그대로 유지. 기기 이름은 다시 입력하고 토큰은 다시 발급해야 하며, 전환하는 동안 한 번 끊김.

> [!WARNING]
> 앱 수를 0으로 내리지 않고 전환하면 파일을 쓰는 옛 앱과 Postgres를 쓰는 새 앱이 겹쳐 돌아 상태가 둘로 갈림. 3번을 건너뛰지 말 것.

1. 새 버전의 이미지와 차트를 파일 저장 그대로 먼저 반영. 그다음 위의 [데이터베이스](#데이터베이스와-계정-만들기)와 [Secret](#secret-두-개-만들기) 준비. 이미 `publicUrl`을 쓰고 있으면 `keygen signing` 대신 지금 쓰는 서명 키 복사. 같은 키를 쓰면 게이트웨이 설정을 바꿀 필요 없음. `sleep 10`은 임시 컨테이너가 뜰 때까지 기다리는 시간

   ```bash
   pod=$(kubectl -n alfredo get pod -l app.kubernetes.io/name=alfredo-app -o name)
   kubectl -n alfredo debug "$pod" --image=busybox --target=alfredo -c copy-key -- sleep 300
   sleep 10
   kubectl -n alfredo exec "$pod" -c copy-key -- cat /proc/1/root/data/signing-key.json > signing-key.json
   ```

2. 웹 화면에서 기기 이름을 적어 두고 토큰을 **모두** 폐기. 남겨 두면 파일로 되돌렸을 때 옛 토큰이 다시 통과
3. `my-values.yaml`에 `replicas: 0`을 넣어 차트를 반영하고, 앱이 모두 끝날 때까지 대기

   ```bash
   kubectl -n alfredo wait --for=delete pod -l app.kubernetes.io/name=alfredo-app --timeout=60s
   ```

4. [값을 넣고 확인하기](#값을-넣고-확인하기)의 `database`와 앱 수를 반영하고 배포가 끝나는지 확인
5. 웹 화면에 로그인해 기기 이름 입력. 토큰은 그 뒤에 발급. 이름이 틀린 채로 도구를 연결하면 엉뚱한 기기가 움직일 수 있음
6. 새 토큰을 도구마다 교체

### 파일로 되돌리기

`alfredo-data` 볼륨은 Postgres를 쓰는 동안에도 남아 있음. 되돌리면 이름은 옮기기 전의 것으로 돌아가고, 토큰은 다시 발급 필요.

1. 웹 화면에서 토큰을 **모두** 폐기. 남겨 두면 나중에 같은 Postgres로 다시 옮겼을 때 옛 토큰이 다시 통과
2. `replicas: 0`을 반영하고 앱이 모두 끝날 때까지 대기. 명령은 위와 같음
3. 값에서 `database`를 지우고 `replicas: 1`로 바꿔 차트 반영
4. 웹 화면의 이름이 실제 기기와 맞는지 확인
5. `publicUrl`을 쓰면 로그의 JWKS가 게이트웨이의 것과 같은지 확인. 앱은 Secret이 아니라 볼륨의 서명 키를 다시 사용하므로, 그동안 키를 바꿨다면 다름. 새어 나가서 바꾼 키라면 파일의 키도 [교체](#서명-키-바꾸기)
6. 토큰을 새로 만들어 도구마다 교체

## 외부 도구 API만 인터넷에 열기

웹 화면과 로그인은 사설망에 두고, 외부 도구 API의 경로 3개만 공개하는 구성. 게이트웨이가 토큰의 서명을 먼저 확인하므로 가짜 토큰은 Alfredo에 닿지 않음. 차트는 공개 주소만 설정하고, 아래 게이트웨이 설정은 만들지 않음.

> [!WARNING]
> 공개 호스트를 통째로 Alfredo에 연결하면 로그인 화면까지 인터넷에 공개. 경로 3개만 정확히 일치(`Exact`)로 열고, 차트의 `host`에는 공개 호스트 입력 금지.

1. 값에 `publicUrl: https://alfredo-api.example.com`을 넣고, `ingressFrom`에 공개 게이트웨이의 파드를 추가한 뒤 차트 반영. Postgres를 쓰면 `alfredo-secret`에 [`signing-key.json`](#secret-두-개-만들기)부터 추가
2. 시작 로그에서 공개 키(JWKS) 확인. 비밀 값이 아니며, `{"keys":` 부터 줄 끝까지 복사

   ```bash
   kubectl -n alfredo logs deploy/alfredo-app | grep JWKS
   ```

3. 게이트웨이에 경로와 토큰 검사 설정. 아래는 Istio 예시이며, `jwks`에 2번의 값 입력
4. 웹 화면에서 토큰을 새로 만들어 도구에 입력. 공개 주소를 설정하기 전에 만든 토큰은 서명이 없어 게이트웨이가 거부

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

- 게이트웨이는 `X-Alfredo-Token`의 서명, `iss`(`alfredo`), `aud`(공개 호스트)를 모두 확인 필요
- `RequestAuthentication`만으로는 토큰 없는 요청이 통과. `AuthorizationPolicy`까지 필요
- 두 번째 규칙은 라우트를 실수로 넓혀도 경로 3개 밖을 막는 용도. `hosts` 끝의 `*`는 `:443`이나 끝점이 붙은 Host까지 포함
- `forwardOriginalToken: true`가 없으면 Istio가 검사한 뒤 헤더를 지워서 모든 요청이 401

열고 나서 집 밖의 네트워크에서 확인. `/`와 `/api/login`은 404나 403, 토큰 없는 `/api/integrations/devices`는 403이어야 정상.

### 토큰 지우기

웹 화면의 **설정**에서 **폐기** 선택. Alfredo가 바로 401로 거부하며 게이트웨이 설정은 그대로 유지. 토큰에 만료가 없으므로 쓰지 않는 토큰은 삭제 필요.

### 서명 키 바꾸기

개인 키는 `signing-key.json`. 파일 저장이면 `alfredo-data` 볼륨에, Postgres를 쓰면 `alfredo-secret`에 저장. 새어 나가도 가짜 토큰이 게이트웨이를 지날 뿐 Alfredo는 거부하지만, 앞단의 차단이 사라지므로 교체 필요.

1. 키 교체. **파일 저장**이면 키 파일을 지우고 다시 시작. 이미지에 셸이 없어 임시 컨테이너 사용

   ```bash
   pod=$(kubectl -n alfredo get pod -l app.kubernetes.io/name=alfredo-app -o name)
   kubectl -n alfredo debug -it "$pod" --image=busybox --target=alfredo -- rm /proc/1/root/data/signing-key.json
   kubectl -n alfredo rollout restart deploy/alfredo-app
   ```

   **Postgres**를 쓰면 새 키를 Secret에 넣고 다시 시작. `image`와 이미지의 플랫폼은 [Secret 만들기](#secret-두-개-만들기) 참고. 끝날 때까지 옛 키로 서명하는 앱이 남아 있으므로, 배포가 끝난 뒤 다음 단계 진행

   ```bash
   docker run --rm "$image" keygen signing > signing-key.json
   kubectl create secret generic alfredo-secret --dry-run=client -o yaml \
     --from-file=signing-key.json > keys.yaml
   kubectl -n alfredo patch secret alfredo-secret --patch-file=keys.yaml
   kubectl -n alfredo rollout restart deploy/alfredo-app
   kubectl -n alfredo rollout status deploy/alfredo-app
   ```

2. 로그의 새 JWKS를 게이트웨이에 반영. 이때부터 전에 만든 토큰은 모두 공개 주소에서 거부
3. 웹 화면에서 토큰을 새로 만들어 도구마다 교체하고 옛 토큰 삭제

키가 새어 나간 것이 아니라면 `keys` 배열에 옛 키와 새 키를 함께 두고, 3번이 끝난 뒤 옛 키를 빼면 끊김 없이 교체 가능. 공개 호스트를 바꿀 때도 `aud`가 달라지므로 토큰을 새로 만들어야 함.

## 운영할 때 주의할 점

- **볼륨 백업은 직접 필요**: 차트에 백업 기능 없음. `alfredo-matter` 볼륨을 잃으면 모든 기기를 다시 등록해야 하므로, 기기를 등록하거나 지운 뒤 사본 저장. 사본이 있으면 누구나 기기를 조작할 수 있으므로 비밀로 보관

  ```bash
  (umask 077; kubectl -n alfredo exec deploy/alfredo -c matter -- \
    tar -C /data --exclude=matter.lock --exclude=matter.pid -cf - certificates config ota server-1-fff1 vendors > alfredo-matter.tar)
  ```

- **같은 저장소로 컨트롤러 두 개 동시 실행 금지**: 다른 컴퓨터에서 돌리던 컨트롤러를 옮길 때는 그쪽을 먼저 중지. 저장소의 잠금 파일은 다른 파드나 컴퓨터의 컨트롤러를 막지 못함. 같은 이유로 컨트롤러 파드의 강제 삭제(`kubectl delete --force`) 금지

### Postgres를 쓸 때

- **Postgres가 멈추면 조작도 중단**: 토큰과 로그인을 확인할 수 없어 외부 도구와 웹 화면 모두 [503 응답](API.md#저장소에-물어볼-수-없을-때). 벽 스위치와 제조사 앱은 계속 동작. Postgres가 돌아오면 저절로 다시 연결. Postgres가 멈춘 동안 새로 뜬 앱은 준비 완료로 바뀌지 않으므로, 모든 앱이 다시 시작하면 503 대신 접속 실패
- **옛 백업으로 되돌리면 지운 토큰이 되살아남**: 되돌리거나 비동기 복제본으로 전환한 뒤에는 웹 화면에서 토큰 목록 확인. Postgres의 백업은 `alfredo-matter`와 따로 필요
- **저장 키를 잃으면 토큰을 모두 다시 발급**: 새 `ALFREDO_STORE_KEY`를 넣으면 전에 만든 토큰과 로그인은 모두 무효. 목록에 남은 옛 토큰은 지우고 새로 생성
- **앱 수를 늘리기 전에 연결 한도 확인**: 계정의 한도는 `앱 수 × 12` 이상. `ALTER ROLE alfredo CONNECTION LIMIT 36;`처럼 변경
- **`alfredo-data` 볼륨은 그대로 유지**: 쓰지 않지만 [파일로 되돌릴 때](#파일로-되돌리기) 필요해 차트가 남겨 둠. 처음부터 Postgres로 설치하면 쓰는 파드가 없어 `Pending`으로 남을 수 있고, 이때 `helm`의 `--wait`는 실패

## 로그에서 볼 수 있는 것

`kubectl -n alfredo logs deploy/alfredo-app`로 확인. 앱이 여러 개면 로그도 앱마다 따로 남으므로 `kubectl -n alfredo logs -l app.kubernetes.io/name=alfredo-app --tail=-1 --prefix` 사용. 클러스터가 지우거나 덮어쓰므로 오래 보관하려면 로그 수집 도구 필요.

| 문구 | 남는 때 | 필드 |
|---|---|---|
| `외부 도구 조작` | 요청마다 | 토큰, 기기, 동작, 값, 상태 코드 |
| `외부 도구 조회` | 첫 요청은 바로, 이어지는 같은 요청은 1시간마다 횟수로 | 토큰, 경로, 상태 코드 |
| `외부 도구 인증 실패` | 첫 실패는 바로, 이어지는 같은 실패는 1분마다 횟수로 | 경로, 토큰이 없었는지 틀렸는지 |
| `외부 도구 요청 제한` | 첫 요청은 바로, 이어지는 같은 요청은 1분마다 횟수로 | 토큰, 경로. 한 토큰의 요청이 너무 많아 429로 거부한 것 |
| `웹 로그인 성공`, `웹 로그인 실패` | 성공은 매번, 실패는 인증 실패와 같음 | 실패한 이유 |
| `연결 토큰 만들기`, `연결 토큰 지우기` | 매번 | 토큰 |
| `기기 등록 시작`, `기기 삭제` | 매번 | 등록 작업 ID, 기기와 노드 |
| `저장소 연결 실패` | 첫 실패는 바로, 이어지는 실패는 경로마다 1분에 한 줄로 묶어 횟수로 | 경로, 원인. Postgres에 물어볼 수 없어 503으로 거부한 것 |
| `Postgres 에 연결했습니다`, `Postgres 에 연결할 수 없습니다…` | 연결될 때마다, 연결하지 못하는 이유가 바뀔 때마다 | 연결하지 못한 이유 |
| `이름과 등록 기록을 저장소와 맞추지 못함…` | 실패할 때마다. 저절로 다시 시도하며, 앱이 켜진 직후 한두 번은 정상 | 원인, 다시 시도할 때까지의 시간 |

- 토큰은 이름(`token`)과 ID(`token_id`)로만 표시. 토큰 원문, 비밀번호, 페어링 코드는 남기지 않음
- 묶은 줄의 `repeated`는 앞줄 뒤에 이어진 횟수, `within`은 묶은 시간, 주소는 마지막 요청의 것
- `peer`는 서버에 직접 접속한 주소라서 Gateway를 거치면 Gateway의 주소
- `forwarded_for_unverified`는 `X-Forwarded-For`의 뒤쪽 주소 3개까지. 프록시가 뒤에 덧붙이므로 앞의 것일수록 지어낸 값일 수 있음. 참고만 하고 차단 기준으로는 사용 금지
- 모르는 조작이 보이면 웹 화면에서 그 토큰 삭제
