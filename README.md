# Alfredo

한국어 | [English](README.en.md)

집 안의 Matter 기기를 웹 화면과 HTTP API로 조작하는 Go 서버

<img src="docs/images/demo.gif" width="560" alt="위쪽 웹 화면에서 거실 조명을 켜고 밝기와 색을 바꾼 뒤, 아래쪽 터미널의 curl 명령으로 조명을 끄고 가상 센서의 창문을 열자 웹 화면이 바로 바뀌는 장면">

가상 Matter 기기에 연결해 촬영한 화면

- **웹 화면**: 휴대폰과 컴퓨터의 브라우저에서 전원, 밝기, 색온도, 색, 난방 목표 온도 조절. 기기 상태가 바뀌면 화면에 바로 반영
- **외부 연결**: 토큰을 만들어 다른 도구에서 HTTP로 기기 조작. 스크립트, iPhone 단축어처럼 HTTP 요청을 보낼 수 있는 도구면 연결 가능
- **기존 앱과 함께 쓰기**: 다른 앱에 이미 등록한 Matter 기기도 새 페어링 코드로 함께 사용
- **집 안에서 동작**: 서버와 기기가 집 네트워크 안에서 직접 통신. Alfredo 계정이나 클라우드 없음

Matter 통신은 [matterjs-server](https://github.com/matter-js/matterjs-server)가 담당하고, Alfredo는 여기에 연결해 웹 화면과 HTTP API 제공. 이 문서의 "컨트롤러"는 matterjs-server를 가리키는 말.

지금은 개념을 확인하는 단계(PoC)이며, Matter 기기를 등록하고 상태를 보고 조작하는 기능만 있음. 자동화, 방별 관리, Matter가 아닌 기기까지 필요하면 [Home Assistant](https://www.home-assistant.io/)가 더 적합.

## 지금 상태

한 사람이 개발하며, 자기 집에서 혼자 쓰는 것이 전제. 화면과 응답 문장은 한국어만 지원. 릴리스와 미리 빌드한 이미지가 없어 소스로 실행.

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
> - **인터넷에 직접 공개 금지**: 공유기에서 포트를 열지 말고, 집 밖에서는 VPN으로 접속. 외부 도구 API만 여는 방법은 [쿠버네티스 문서](docs/kubernetes.md#외부-도구-api만-인터넷에-열기) 참고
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

### 조명, 도어락, 온도조절기 더하기

없어도 되는 선택 단계. 셋 모두 Matter 표준 단체의 예제 앱. 이미지가 커서 약 2.7GB 내려받기와 약 11GB의 디스크 필요. arm64 전용이라 Apple Silicon Mac이나 arm64 Linux에서 실행 가능.

```bash
docker compose up -d
```

| 가상 기기 | 페어링 코드 |
|---|---|
| 색 조명 | `34970112332` |
| 도어락 (상태만 표시) | `24970112330` |
| 온도조절기 | `14970112338` |

### 끝내기

`Ctrl+C`로 서버를 끄고 가상 기기 삭제. 가상 기기의 등록 정보도 함께 삭제.

```bash
docker compose down -v
```

## 실제 기기

기기와 같은 네트워크에 있는 컴퓨터에서 컨트롤러를 직접 실행하는 방식. macOS의 Docker 안에서는 집 안의 기기가 보이지 않기 때문. [Node.js](https://nodejs.org/) 22.13 이상 필요.

```bash
mkdir -p -m 700 ~/.alfredo
npx --yes matter-server@1.6.2 \
  --listen-address ~/.alfredo/matter.sock \
  --storage-path ~/.alfredo/matter \
  --primary-interface en0
```

`en0`은 집 네트워크에 연결된 인터페이스 이름으로 변경. **`--listen-address`를 빼거나 IP 주소로 바꾸는 것은 금지.** 다른 터미널의 저장소 폴더에서 Alfredo 실행.

```bash
ALFREDO_MATTER_URL=unix://$HOME/.alfredo/matter.sock \
  ALFREDO_PASSWORD=원하는비밀번호 go run ./cmd/alfredo
```

새 Wi-Fi 기기는 제조사 앱에 먼저 등록하고, 그 앱에서 만든 새 페어링 코드를 Alfredo에 입력. 네트워크 조건, 페어링 코드를 얻는 방법, 문제 해결은 [실제 기기 연결하기](docs/real-devices.md) 참고.

## 다른 도구에서 조작하기

웹 화면의 **설정**에서 만든 토큰을 `X-Alfredo-Token` 헤더에 넣어 요청. 토큰의 권한은 기기 조회와 조작뿐. `device`에는 웹 화면에 보이는 기기 이름 사용.

```bash
curl http://127.0.0.1:8090/api/integrations/command \
  -H "X-Alfredo-Token: 내토큰" \
  -H "Accept: text/plain" \
  -d '{"device":"Virtual plug","action":"on"}'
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
| `ALFREDO_DATA_DIR` | `data` | Postgres를 쓰지 않을 때 기기 이름과 토큰의 해시, 등록에 쓴 페어링 코드의 해시, 토큰 서명 키를 저장하는 폴더 |
| `ALFREDO_SECURE_COOKIE` | `false` | HTTPS로만 접속하면 `true` |
| `ALFREDO_PUBLIC_URL` | 없음 | 외부 도구가 인터넷에서 쓰는 주소. 예: `https://alfredo-api.example.com`. 포트와 경로 없이 입력. [게이트웨이 설정](docs/kubernetes.md#외부-도구-api만-인터넷에-열기) 필요 |
| `ALFREDO_DATABASE_URL` | 없음 | 상태를 저장할 Postgres의 주소. 비우면 `ALFREDO_DATA_DIR`에 저장. 다른 컴퓨터의 Postgres에는 `sslmode=verify-full` 필요 |
| `ALFREDO_STORE_KEY` | 없음 | Postgres를 쓰면 필수. `alfredo keygen store`가 출력하는 값 |
| `ALFREDO_SIGNING_KEY_FILE` | 없음 | Postgres와 `ALFREDO_PUBLIC_URL`을 함께 쓰면 필수. `alfredo keygen signing`의 출력을 저장한 파일의 경로 |

- `0.0.0.0`으로 열면 같은 네트워크의 누구나 로그인 화면에 접근 가능. HTTP는 암호화되지 않으므로 믿을 수 있는 집 네트워크나 VPN 안에서만 사용
- 서버를 다시 시작해도 토큰과 기기 이름은 유지. 웹 로그인은 Postgres를 쓸 때만 유지되고, 아니면 다시 로그인 필요
- Postgres는 앱을 여러 개 띄울 때 필요. 준비 방법은 [쿠버네티스 문서](docs/kubernetes.md#postgres로-앱-여러-개-띄우기) 참고

## 쿠버네티스에 배포하기

컨트롤러와 Alfredo를 각각의 파드로 올리는 Helm 차트 제공. 이미지는 직접 빌드 필요. 준비할 것, 설정 값, 배포 순서, 백업은 [쿠버네티스에 배포하기](docs/kubernetes.md) 참고.

## 문의와 기여

- **버그와 질문**: [GitHub 이슈](https://github.com/zzzinho/alfredo/issues)
- **보안 취약점**: 공개 이슈 대신 [SECURITY.md](SECURITY.md)의 비공개 신고
- **개발**: 테스트 명령과 CI가 확인하는 항목은 [CONTRIBUTING.md](CONTRIBUTING.md), 구조와 결정 이유는 [docs/DESIGN.md](docs/DESIGN.md)

## 라이선스

[Apache License 2.0](LICENSE)
