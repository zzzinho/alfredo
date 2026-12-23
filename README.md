# Alfredo

Matter 프로토콜로 IoT 스마트홈 기기를 조작하는 서버.

비즈니스 서버(FastAPI)는 Matter 프로토콜 처리를 [`python-matter-server`](https://github.com/home-assistant-libs/python-matter-server)(CHIP SDK 래퍼)에 위임하는 2계층 구조다. 우리 서버는 Matter 용어상 **Controller + Commissioner** 역할을 한다.

```
[클라이언트/앱]
     │ REST (HTTP)
     ▼
[Alfredo 비즈니스 서버]   ← 이 저장소 (FastAPI, 호스트 실행)
     │ WebSocket (ws://localhost:5580/ws)
     ▼
[python-matter-server]    ← docker-compose, CHIP SDK 포함
     │ Matter over IP (IPv6 mDNS 디스커버리 + PASE/CASE)
     ▼
[chip-lighting-app 에뮬레이터]  ← docker-compose
```

## 현재 범위 (Iteration 1 / MVP)

기기 1대 **커미셔닝 → on/off → 상태 조회**의 최소 end-to-end. 테스트는 실물 기기
없이 `chip-lighting-app` 에뮬레이터로 한다.

| Method | Path | 동작 |
|--------|------|------|
| GET  | `/devices/discover` | 기기 탐색 (컨테이너 네트워크 + 호스트 LAN 동시) |
| POST | `/devices/commission` | body `{"code": "..."}` → `{"node_id": N}` |
| GET  | `/devices` | 커미셔닝된 노드 목록 |
| POST | `/devices/{node_id}/on` | OnOff On (204) |
| POST | `/devices/{node_id}/off` | OnOff Off (204) |
| GET  | `/devices/{node_id}/state` | `{"node_id": N, "on": bool}` |
| GET  | `/health` | 서버/matter-server 상태 |

## 사전 준비

- Docker Desktop (실행 중)
- Python 3.11+

## 실행

### 1. Matter 인프라 기동 (matter-server + 에뮬레이터)

```bash
docker compose up -d
docker compose logs -f matter-server   # "successfully initialized" 확인
```

에뮬레이터 기본 페어링 정보: discriminator `3840`, passcode `20202021`
→ 수동 페어링 코드 **`34970112332`**.

### 2. 앱 실행

```bash
python3 -m venv .venv
.venv/bin/pip install -e ".[dev]"
cp .env.example .env                    # 필요시 값 조정
.venv/bin/uvicorn alfredo.main:app --reload
```

### 3. end-to-end 검증

```bash
# 탐색 (mDNS 스캔, 수 초 소요)
curl localhost:8000/devices/discover
# -> [{"source":"server","instance_name":"D213...","long_discriminator":3840,
#      "device_name":"Test Bulb","addresses":["fd11:a1f0:d000::3"],...}]

# 커미셔닝
curl -X POST localhost:8000/devices/commission \
  -H 'content-type: application/json' -d '{"code":"34970112332"}'
# -> {"node_id": N}

curl -X POST localhost:8000/devices/$N/on      # 에뮬레이터 로그에 OnOff 변화
curl localhost:8000/devices/$N/state           # {"node_id":N,"on":true}
curl -X POST localhost:8000/devices/$N/off
```

## 테스트

```bash
.venv/bin/pytest          # 유닛 테스트(가짜 게이트웨이로 라우팅 검증)
```

## Iteration 0 스파이크

멀티캐스트 디스커버리/커미셔닝이 macOS Docker에서 동작하는지 먼저 증명하는
스크립트:

```bash
.venv/bin/python spike/commission_test.py
```

## 알려진 제약 / 다음 단계

- **디스커버리는 두 군데를 동시에 본다** (`source` 필드로 구분):
  - `server` — matter-server가 보는 compose 브리지 네트워크. macOS Docker는
    `--network=host`가 없어서 여기서는 **에뮬레이터만** 보이고 호스트 Wi-Fi의 실물
    기기는 안 보인다.
  - `lan` — 우리 호스트가 붙어 있는 실제 Wi-Fi/LAN (`src/alfredo/lan_discovery.py`).
    실물 기기는 이쪽에서만 잡힌다.
- ⚠️ **macOS 15+ 로컬 네트워크 권한이 없으면 `lan` 스캔은 항상 빈 결과다.** 권한이
  없으면 프로세스의 LAN 송신이 전부 `[Errno 65] No route to host`로 막힌다(멀티캐스트
  뿐 아니라 유니캐스트도). 시스템 설정 → 개인정보 보호 및 보안 → **로컬 네트워크**에서
  사용하는 터미널 앱(iTerm/Terminal/VS Code)을 켤 것. 확인:
  ```bash
  .venv/bin/python -m alfredo.lan_discovery     # 광고 중인 기기를 JSON으로 출력
  dns-sd -B _matterc._udp local.                # 시스템 mDNSResponder로 교차 확인
  ```
- 찾아도 **실물 기기 커미셔닝은 macOS에서 안 된다.** 커미셔닝은 matter-server가
  수행하는데 컨테이너가 그 기기에 닿지 못하기 때문. 실물 기기를 쓰려면 matter-server를
  `--network=host`가 되는 Linux 호스트에서 돌려야 한다.
- 이미 커미셔닝된 노드는 `server` 스캔에 안 나온다(`_matter._tcp`로 광고) → `/devices` 사용.
  `lan` 스캔은 `_matter._tcp`도 함께 본다.
- `docker-compose.yml`의 matter-server entrypoint는 업스트림 버그 한 줄을 sed로 패치한다.
  퍼블리시된 최신 이미지 8.1.0의 `discover`가 `x.supportsTcp`를 읽는데 번들 CHIP SDK는
  그 필드를 `supportsTcpClient/Server`로 개명해서 항상 실패한다. 업스트림은 8.1.1에서
  고쳤으나 아직 ghcr에 이미지가 없다 → 올라오면 오버라이드 삭제하고 태그만 올릴 것.
- python-matter-server(및 CHIP SDK)는 Linux/macOS만 지원, Windows 불가.
- macOS Docker는 `--network=host` 미지원 → 멀티캐스트가 필요한 matter-server와
  에뮬레이터를 같은 컨테이너 네트워크(같은 LinuxKit VM)에 둔다.
- 백로그: 상태 실시간 푸시(구독), 밝기/색 제어(LevelControl/ColorControl),
  영속성(별칭/메타데이터), 실물 기기 + Thread(Border Router), 인증/권한.
