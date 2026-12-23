# Alfredo

한국어 | [English](README.en.md)

집 안의 Matter 기기를 웹 화면과 HTTP API로 조작하는 Go 서버

<img src="docs/images/demo.gif" width="560" alt="위쪽 웹 화면에서 거실 조명을 켜고 밝기와 색을 바꾼 뒤, 아래쪽 터미널의 curl 명령으로 조명을 끄고 가상 센서의 창문을 열자 웹 화면이 바로 바뀌는 장면">

가상 Matter 기기에 연결해 촬영한 화면

- **웹 화면**: 휴대폰과 컴퓨터의 브라우저에서 전원, 밝기, 색온도, 색, 난방 목표 온도 조절. 기기 상태가 바뀌면 화면에 바로 반영
- **외부 연결**: 토큰을 만들어 다른 도구에서 HTTP로 기기 조작. 스크립트, iPhone 단축어처럼 HTTP 요청을 보낼 수 있는 도구면 연결 가능
- **기존 앱과 함께 쓰기**: 다른 앱에 이미 등록한 Matter 기기도 새 페어링 코드로 함께 사용
- **집 안에서 동작**: 서버와 기기가 집 네트워크 안에서 직접 통신. Alfredo 계정이나 클라우드 없음

<p>
  <img src="docs/images/phone-devices.png" width="280" alt="휴대폰 화면: 기기 목록">
  <img src="docs/images/phone-light.png" width="280" alt="휴대폰 화면: 조명의 밝기, 색온도, 색 조절">
</p>

## 지금 상태

개념을 확인하는 단계(PoC). 한 사람이 자기 집에서 쓰는 것이 전제. 화면과 응답 문장은 한국어만 지원.

| 대상 | 확인한 정도 |
|---|---|
| Wi-Fi 전구 `WiZ A.E26` | 실제 기기로 등록과 조작 확인 |
| 조명, 플러그, 온도조절기, 문 열림·온도·습도 센서 | 가상 기기로 확인 |
| 도어락 | 가상 기기로 상태 표시만 확인. 열고 잠그는 기능 없음 |
| Thread 기기, 브리지 뒤의 기기 | 미확인 |
| iPhone 단축어 | 시뮬레이터에서 확인. 실제 iPhone은 미확인 |

아직 없는 기능: 도어락 조작, 방과 장면, 자동화, 블루투스로 새 기기 직접 등록, Thread 설정, 여러 사용자, 카메라 QR 스캔

## 먼저 알아 둘 보안

> [!WARNING]
> - **인터넷에 직접 공개 금지**: 공유기에서 포트를 열지 말고, 집 밖에서는 VPN으로 접속
> - **긴 비밀번호 필요**: 비밀번호 하나로 모든 기기의 조작과 삭제 가능
> - **실제 기기에는 Matter 컨트롤러를 유닉스 소켓으로만 열기**: 컨트롤러 API에 인증 없음. TCP로 열면 `127.0.0.1`이어도 그 컴퓨터의 브라우저에서 연 웹 페이지가 기기를 조작할 수 있음
> - **데이터 폴더와 컨트롤러 저장소는 비밀**: 컨트롤러 저장소에 기기를 조작하는 키 포함. 공유와 커밋 금지

지키는 것과 지키지 않는 것의 목록은 [SECURITY.md](SECURITY.md) 참고.

## 가상 기기로 실행하기

실제 기기 없이 실행 가능. [Go](https://go.dev/dl/) 1.27.5 이상과 [Docker](https://docs.docker.com/get-started/get-docker/) 필요.

1. 저장소를 받고 Matter 컨트롤러, 가상 센서, 가상 플러그 실행. 이미지 크기는 약 125MB

   ```bash
   git clone https://github.com/zzzinho/alfredo.git
   cd alfredo
   docker compose up -d matter sensor plug
   ```

2. Alfredo 실행

   ```bash
   ALFREDO_PASSWORD=원하는비밀번호 go run ./cmd/alfredo
   ```

3. <http://127.0.0.1:8090>을 열고 로그인
4. **기기 추가**에 플러그의 코드 `01693312333`을 넣고 **등록 시작** 선택. 몇 초 뒤 "등록했습니다" 표시
5. **기기**에서 `Virtual plug` 켜고 끄기. 센서의 등록 코드는 `04970112335`

센서를 등록한 뒤 다음 명령을 보내면 화면의 문 열림 센서가 "열림"으로 변경.

```bash
curl -X POST 127.0.0.1:5581/contact/booleanState/stateValue -d false
```

끝나면 `Ctrl+C`로 서버를 끄고 가상 기기 삭제. 가상 기기의 등록 정보도 함께 삭제.

```bash
docker compose down -v
```

### 조명, 도어락, 온도조절기 더하기

셋 모두 Matter 표준 단체의 예제 앱. 이미지가 커서 약 2.7GB 내려받기와 약 11GB의 디스크 필요. arm64 전용이라 Apple Silicon Mac이나 arm64 Linux에서 실행 가능.

```bash
docker compose up -d
```

| 가상 기기 | 페어링 코드 |
|---|---|
| 색 조명 | `34970112332` |
| 도어락 (상태만 표시) | `24970112330` |
| 온도조절기 | `14970112338` |

## 실제 기기

기기와 같은 네트워크에 있는 컴퓨터에서 컨트롤러를 직접 실행하는 방식. macOS의 Docker 안에서는 집 안의 기기가 보이지 않기 때문. 명령, 네트워크 조건, 페어링 코드를 얻는 방법, 문제 해결은 [실제 기기 연결하기](docs/real-devices.md) 참고.

## 다른 도구에서 조작하기

웹 화면의 **설정**에서 만든 토큰을 `Authorization` 헤더에 넣어 요청. 토큰의 권한은 기기 조회와 조작뿐.

```bash
curl http://127.0.0.1:8090/api/integrations/command \
  -H "Authorization: Bearer 내토큰" \
  -H "Accept: text/plain" \
  -d '{"device":"거실 조명","action":"on"}'
```

- [외부 도구 연결하기](docs/integrations.md)
- [iPhone 단축어](docs/shortcuts.md)
- [HTTP API](docs/API.md)

## 설정

| 환경 변수 | 기본값 | 뜻 |
|---|---|---|
| `ALFREDO_PASSWORD` | 없음 (필수) | 웹 화면의 비밀번호 |
| `ALFREDO_ADDR` | `127.0.0.1:8090` | 여는 주소. 다른 기기에서 접속하려면 `0.0.0.0:8090` |
| `ALFREDO_MATTER_URL` | `ws://127.0.0.1:5580/ws` | Matter 컨트롤러의 주소. 실제 기기에는 `unix:///절대/경로.sock` 사용 |
| `ALFREDO_DATA_DIR` | `data` | 기기 이름과 토큰의 해시를 저장하는 폴더 |
| `ALFREDO_SECURE_COOKIE` | `false` | HTTPS로만 접속하면 `true` |

- `0.0.0.0`으로 열면 같은 네트워크의 누구나 로그인 화면에 접근 가능. HTTP는 암호화되지 않으므로 믿을 수 있는 집 네트워크나 VPN 안에서만 사용
- 서버 재시작 시 웹 로그인 다시 필요. 토큰과 기기 이름은 유지

## 쿠버네티스에 배포하기

[deploy/alfredo](deploy/alfredo)는 컨트롤러와 Alfredo를 파드 하나에 올리는 Helm 차트. 이 저장소 주인의 클러스터에 맞춘 값이 들어 있어 그대로는 다른 클러스터에서 사용 불가.

### 자기 클러스터에 맞게 바꿀 값

| 위치 | 값 | 바꿀 내용 |
|---|---|---|
| [values.yaml](deploy/alfredo/values.yaml) | `image` | 직접 빌드해 올린 이미지의 주소와 digest |
| | `host` | 웹 화면을 열 HTTPS 호스트 이름 |
| | `primaryInterface` | 기기와 같은 네트워크에 붙은 노드의 인터페이스 이름 |
| [deployment.yaml](deploy/alfredo/templates/deployment.yaml) | `nodeSelector` | 기기와 같은 네트워크에 있는 노드의 이름 |
| [httproute.yaml](deploy/alfredo/templates/httproute.yaml) | `parentRefs` | HTTPS를 처리하는 Gateway의 이름과 네임스페이스. 인터넷에 공개하지 않는 Gateway 사용 |
| [pvc.yaml](deploy/alfredo/templates/pvc.yaml) | `storageClassName` | 클러스터의 StorageClass 이름 |

차트에 없어서 따로 준비할 것:

- Gateway API를 지원하는 Gateway와 `host`를 가리키는 DNS
- `hostNetwork` 파드를 허용하는 네임스페이스. 아래 명령은 `alfredo` 기준
- 비밀번호를 담은 Secret. 이름은 `alfredo-secret`, 키는 `ALFREDO_PASSWORD`

### 배포와 버전 올리기

이미지를 먼저, 차트를 나중에 반영하는 순서. 반대로 하면 이미지가 없어 파드 시작 불가.

1. 이미지를 빌드해 올리고 digest 확인. `linux/amd64`는 노드의 플랫폼에 맞게 변경

   ```bash
   docker buildx build --platform linux/amd64 --push -t <레지스트리>/alfredo:<버전> .
   docker buildx imagetools inspect <레지스트리>/alfredo:<버전> | grep -m1 Digest
   ```

2. `values.yaml`의 `image`를 `<레지스트리>/alfredo:<버전>@<digest>`로 변경
3. 차트 반영. Argo CD 같은 GitOps 도구를 쓰면 이 명령 대신 변경을 저장소에 반영

   ```bash
   helm upgrade --install alfredo deploy/alfredo --namespace alfredo
   ```

컨트롤러 버전은 `values.yaml`의 `matterImage`와 [compose.yml](compose.yml)을 함께 변경. 새 버전이 저장소 형식을 바꾸면 되돌릴 수 없으므로 백업 먼저 필요.

### 운영할 때 주의할 점

- **볼륨 백업은 직접 필요**: 차트에 백업 기능 없음. `alfredo-matter` 볼륨을 잃으면 모든 기기를 다시 등록해야 하므로, 기기를 등록하거나 지운 뒤 사본 저장. 사본이 있으면 누구나 기기를 조작할 수 있으므로 비밀로 보관

  ```bash
  (umask 077; kubectl -n alfredo exec deploy/alfredo -c matter -- \
    tar -C /data --exclude=matter.lock --exclude=matter.pid -cf - certificates config ota server-1-fff1 vendors > alfredo-matter.tar)
  ```

- **같은 저장소로 컨트롤러 두 개 동시 실행 금지**: 다른 컴퓨터에서 돌리던 컨트롤러를 옮길 때는 그쪽을 먼저 중지
- **HTTPS 주소만 사용**: 파드가 노드의 네트워크를 그대로 써서 같은 네트워크의 기기는 `http://<노드 IP>:18090`에도 접근 가능. 이 주소는 암호화되지 않고, `ALFREDO_SECURE_COOKIE=true` 때문에 웹 로그인도 유지되지 않음

## 구조와 개발

Matter 통신은 [matterjs-server](https://github.com/matter-js/matterjs-server)가 담당. 이 문서의 "컨트롤러"는 이 프로그램을 가리키는 말. 구조와 결정 이유는 [docs/DESIGN.md](docs/DESIGN.md), 조사 기록은 [docs/research](docs/research) 참고.

```bash
go test -race ./...
```

컨트롤러까지 이어서 시험할 때는 가상 기기를 모두 새로 띄우고 등록하지 않은 상태에서 실행. 시험이 끝나면 가상 기기의 등록 상태 변경.

```bash
ALFREDO_LIVE_MATTER_URL=ws://127.0.0.1:5580/ws ALFREDO_LIVE_SENSOR_URL=http://127.0.0.1:5581 go test -run TestLive ./internal/matterjs/
```

## 라이선스

[Apache License 2.0](LICENSE)
