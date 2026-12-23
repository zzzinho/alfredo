# 쿠버네티스에 배포하기

한국어 | [English](kubernetes.en.md)

[deploy/alfredo](../deploy/alfredo)는 컨트롤러와 Alfredo를 각각의 파드로 올리는 Helm 차트. 컨트롤러만 노드의 네트워크를 쓰고, 두 파드는 작은 볼륨에 둔 유닉스 소켓으로 연결. 미리 빌드한 이미지가 없으므로 이미지를 직접 빌드해 사용.

## 준비

- 기기와 같은 네트워크에 연결된 노드. 컨트롤러 파드가 `hostNetwork`로 노드의 네트워크를 그대로 사용
- `hostNetwork` 파드를 허용하는 네임스페이스. 아래 명령은 `alfredo` 기준
- NetworkPolicy를 적용하는 CNI(Calico, Cilium 등). 적용하지 않는 CNI에서는 아래 `ingressFrom`이 효과 없이 무시됨
- 비밀번호를 담은 Secret. 이름은 `alfredo-secret`, 키는 `ALFREDO_PASSWORD`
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
| `storageClassName` | 선택 | 비우면 클러스터의 기본 StorageClass 사용 |

`ingressFrom`에는 보통 `gateway`의 파드를 지정. 라벨은 Gateway 구현마다 다르므로 `kubectl get pods -A --show-labels`로 확인. 목록에 없는 파드는 Alfredo에 접속 불가이고, Alfredo에서 나가는 연결은 모두 차단.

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

## 운영할 때 주의할 점

- **볼륨 백업은 직접 필요**: 차트에 백업 기능 없음. `alfredo-matter` 볼륨을 잃으면 모든 기기를 다시 등록해야 하므로, 기기를 등록하거나 지운 뒤 사본 저장. 사본이 있으면 누구나 기기를 조작할 수 있으므로 비밀로 보관

  ```bash
  (umask 077; kubectl -n alfredo exec deploy/alfredo -c matter -- \
    tar -C /data --exclude=matter.lock --exclude=matter.pid -cf - certificates config ota server-1-fff1 vendors > alfredo-matter.tar)
  ```

- **같은 저장소로 컨트롤러 두 개 동시 실행 금지**: 다른 컴퓨터에서 돌리던 컨트롤러를 옮길 때는 그쪽을 먼저 중지. 저장소의 잠금 파일은 다른 파드나 컴퓨터의 컨트롤러를 막지 못함. 같은 이유로 컨트롤러 파드의 강제 삭제(`kubectl delete --force`) 금지

## 로그에서 볼 수 있는 것

`kubectl -n alfredo logs deploy/alfredo-app`로 확인. 클러스터가 지우거나 덮어쓰므로 오래 보관하려면 로그 수집 도구 필요.

| 문구 | 남는 때 | 필드 |
|---|---|---|
| `외부 도구 조작` | 요청마다 | 토큰, 기기, 동작, 값, 상태 코드 |
| `외부 도구 조회` | 첫 요청은 바로, 이어지는 같은 요청은 1시간마다 횟수로 | 토큰, 경로, 상태 코드 |
| `외부 도구 인증 실패` | 첫 실패는 바로, 이어지는 같은 실패는 1분마다 횟수로 | 경로, 토큰이 없었는지 틀렸는지 |
| `웹 로그인 성공`, `웹 로그인 실패` | 성공은 매번, 실패는 인증 실패와 같음 | 실패한 이유 |
| `연결 토큰 만들기`, `연결 토큰 지우기` | 매번 | 토큰 |
| `기기 등록 시작`, `기기 삭제` | 매번 | 등록 작업 ID, 기기와 노드 |

- 토큰은 이름(`token`)과 ID(`token_id`)로만 표시. 토큰 원문, 비밀번호, 페어링 코드는 남기지 않음
- 묶은 줄의 `repeated`는 앞줄 뒤에 이어진 횟수, `within`은 묶은 시간, 주소는 마지막 요청의 것
- `peer`는 서버에 직접 접속한 주소라서 Gateway를 거치면 Gateway의 주소
- `forwarded_for_unverified`는 `X-Forwarded-For`의 뒤쪽 주소 3개까지. 프록시가 뒤에 덧붙이므로 앞의 것일수록 지어낸 값일 수 있음. 참고만 하고 차단 기준으로는 사용 금지
- 모르는 조작이 보이면 웹 화면에서 그 토큰 삭제
