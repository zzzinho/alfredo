# Alfredo

집 안의 Matter 기기를 한 서버에 연결하고, 웹 UI와 iPhone 단축어로 조작한다. Go로 만들었고 지금은 PoC다.

- 설계와 결정: [docs/DESIGN.md](docs/DESIGN.md)
- HTTP API: [docs/API.md](docs/API.md)
- iPhone 단축어: [docs/shortcuts.md](docs/shortcuts.md)
- 조사 기록: [docs/research](docs/research)

## 가상 기기로 실행하기

Go 1.27과 Docker가 필요하다.

```bash
docker compose up -d                              # Matter 컨트롤러와 가상 기기 5대
ALFREDO_PASSWORD=원하는비밀번호 go run ./cmd/alfredo
```

<http://127.0.0.1:8090>을 열고 로그인한 뒤, **기기 추가**에 페어링 코드를 넣는다.

| 가상 기기 | 페어링 코드 |
|---|---|
| 색 조명 | `34970112332` |
| 도어락 (상태만 표시) | `24970112330` |
| 온도조절기 | `14970112338` |
| 센서 (문 열림, 온도, 습도) | `04970112335` |
| 플러그 | `01693312333` |

센서 값을 바꾸는 명령은 [compose.yml](compose.yml) 주석에 있다. 끝나면 `docker compose down -v`로 지운다. 가상 기기의 등록 정보도 함께 사라진다.

## 설정

| 환경 변수 | 기본값 | 뜻 |
|---|---|---|
| `ALFREDO_PASSWORD` | 없음 (필수) | 웹 UI 비밀번호 |
| `ALFREDO_ADDR` | `127.0.0.1:8090` | 여는 주소. iPhone에서 접속하려면 `0.0.0.0:8090` |
| `ALFREDO_MATTER_URL` | `ws://127.0.0.1:5580/ws` | matterjs-server 주소. 실제 기기에는 `unix:///절대/경로.sock`을 쓴다 |
| `ALFREDO_DATA_DIR` | `data` | 기기 이름과 토큰을 저장하는 폴더 |
| `ALFREDO_SECURE_COOKIE` | `false` | HTTPS로만 접속하면 `true` |

서버를 다시 켜면 웹 로그인을 다시 해야 한다. 단축어 토큰과 기기 이름은 그대로다.

`0.0.0.0`으로 열면 같은 네트워크의 누구나 로그인 화면에 닿는다. HTTP는 암호화되지 않으니 믿을 수 있는 집 네트워크나 VPN 안에서만 쓴다.

## 실제 기기

macOS Docker 안의 컨트롤러는 집 안의 실제 기기를 보지 못한다. 기기와 같은 네트워크에 있는 컴퓨터에서 컨트롤러를 직접 실행한다. Node 22.13 이상이 필요하다.

```bash
mkdir -p -m 700 ~/.alfredo
npx --yes matter-server@1.6.2 \
  --listen-address ~/.alfredo/matter.sock \
  --storage-path ~/.alfredo/matter \
  --primary-interface en0
```

`en0`은 집 네트워크에 연결된 인터페이스 이름으로 바꾼다. 다른 터미널에서 Alfredo를 실행한다.

```bash
ALFREDO_MATTER_URL=unix://$HOME/.alfredo/matter.sock ALFREDO_PASSWORD=원하는비밀번호 go run ./cmd/alfredo
```

- **`--listen-address`를 빼거나 IP 주소로 바꾸지 않는다.** 컨트롤러의 API에는 인증이 없다. TCP로 열면 `127.0.0.1`이어도 그 컴퓨터의 브라우저에서 연 웹 페이지가 도어락을 열 수 있다.
- `~/.alfredo/matter`를 지우면 모든 기기를 다시 등록해야 한다.

이 명령으로 컨트롤러와 Alfredo가 연결되는 것까지 확인했다. 실제 기기로는 아직 시험하지 않았다. 상시 운영 방법은 [조사 문서](docs/research/04-real-devices-and-deploy.md)에 있다.

## 테스트

```bash
go test -race ./...

# 막 띄운 compose 환경에서, 등록된 기기가 없을 때 돌린다. 끝나면 가상 기기의 등록 상태가 바뀐다.
ALFREDO_LIVE_MATTER_URL=ws://127.0.0.1:5580/ws ALFREDO_LIVE_SENSOR_URL=http://127.0.0.1:5581 go test -run TestLive ./internal/matterjs/
```

이전 Python 버전은 `python-mvp` 태그에 있다.
