# matterjs-server 실측: WebSocket 프로토콜과 데이터 모양

Go 클라이언트가 matterjs-server 와 주고받을 메시지를 실제로 실행해 확인한 기록. 2026-12-23 기준.

표시의 뜻: **실측** 은 직접 실행해 본 것, **소스** 는 matterjs-server 저장소의 문서나 코드에서 읽은 것, **추론** 은 둘에서 이끌어 낸 것

## 1. 요약

- Go 로 다시 쓰기 전의 Python 판 Alfredo 가 쓰던 다섯 명령은 요청을 바꾸지 않고 그대로 사용 가능. 성공 응답도 필드가 추가됐을 뿐 같은 모양. 오류 코드는 다름. (실측, 두 서버에 같은 요청을 보내 비교)
- macOS 에서 Docker 없이 `npm install matter-server` 로 실행 가능. 호스트에서 띄운 가상 기기의 등록과 조작 성공. (실측)
- 조명, 도어락, 온도조절기, 센서(접촉·온도·습도), 플러그를 등록하고 상태 변화를 이벤트로 수신. (실측)
- 가장 위험한 동작: **꺼진 기기에 보낸 명령은 곧바로 실패하지 않고, 기다리는 동안 기기가 돌아오면 그때 실행됨.** 자세한 내용은 7절 참고. (실측)

## 2. 시험한 버전

| 대상 | 버전 |
|---|---|
| npm `matter-server` | 1.6.2 (matter.js 0.18.2, Node 22.13 이상 필요) |
| Docker `ghcr.io/matter-js/matterjs-server:stable` | 1.6.2, `sha256:586a52ccca1f6818f852751c0df6668a5111fc25384bb24478a27b566b994dbb` |
| 가상 기기 `connectedhomeip/chip-cert-bins:ad9cf715…` | `sha256:556625367e9b3554cc8c75fd0e2f52a517d87f96c9f336510149e8b6677cd66a` |
| 비교 대상 `python-matter-server:stable` | SDK 2025.7.0, schema 11 |
| 프로토콜 | `schema_version` 15, `min_supported_schema_version` 11 |
| 읽은 소스 | matter-js/matterjs-server main `0d10ba7568609a15f79bb6d6575bd37b340b7335` (1.6.2 보다 며칠 뒤) |

## 3. 연결과 메시지 형식

주소는 `ws://<호스트>:5580/ws`. 인증 없음. 기본값은 모든 인터페이스에 열리므로 `--listen-address 127.0.0.1` 로 좁혀야 함. 같은 포트의 `/` 는 웹 대시보드. (실측)

1. 접속하면 서버가 먼저 서버 정보를 전송. `event` 도 `message_id` 도 없음. 원본은 `fixtures/server_info.json`
2. 요청은 `{"message_id":"1","command":"…","args":{…}}`. `args` 는 생략 가능
3. 성공은 `{"message_id","result"}`, 실패는 `{"message_id","error_code","details"}` 에 선택 필드 `reason`, `status`, `cluster_status` 추가. **`error_code` 는 0 일 수 있음.** 실패 여부는 값이 아니라 필드가 있는지로 판별. (실측)
4. 이벤트는 `{"event","data"}`. `start_listening` 을 보낸 연결에만 전송. (이벤트 수신은 실측, 제한은 소스)
5. JSON 이 아닌 프레임이나 `message_id` 가 없는 요청에는 `message_id` 가 `""` 인 응답이 옴. (실측)

응답은 보낸 순서대로 오지 않음. 꺼진 기기에 보낸 명령이 15초 걸리는 동안 같은 연결로 다른 조명에 보낸 명령 10개는 3~10ms 에 완료. (실측) 그래서 요청과 응답은 `message_id` 로 짝을 맞춰야 함.

## 4. 명령

### 4.1 이전 코드가 쓰던 명령

이전 코드는 Go 로 다시 쓰기 전의 Python 판 Alfredo. 표의 Python 서버는 python-matter-server.

| 명령 | args | result | Python 서버와 비교 (실측) |
|---|---|---|---|
| `commission_with_code` | `code`, `network_only`, 선택 `discovery_timeout_s` | 노드 객체 | `matter_version`, `endpoint_parents` 추가. 잘못된 코드의 `error_code` 가 1 에서 8 로 바뀜 |
| `discover` | 없음 | 기기 배열 | Python 이미지는 `supportsTcp` 오류로 실패. 새 서버는 약 3초 걸려 성공 |
| `get_nodes` | 선택 `only_available` | 노드 객체 배열 | 추가 필드만 다름 |
| `device_command` | `node_id`, `endpoint_id`, `cluster_id`, `command_name`, `payload` | 응답이 없는 명령은 `null` | 같음. Python 은 `On` 만, 새 서버는 `On` 과 `on` 을 모두 받음 |
| `read_attribute` | `node_id`, `attribute_path` (문자열 또는 배열) | `{"1/6/0": true}` | 같음 |

노드 객체의 필드는 `node_id`, `date_commissioned`, `last_interview`, `interview_version`, `available`, `is_bridge`, `attributes`, `attribute_subscriptions`(항상 빈 배열), `matter_version`, `endpoint_parents`. `attributes` 는 `"endpoint/cluster/attribute"` 를 키로 하는 평평한 객체.

### 4.2 그 밖의 명령

모두 실행해 본 명령. 전체 목록은 저장소의 `docs/websockets_api.md` 에 있음.

| 명령 | args | result |
|---|---|---|
| `start_listening` | 없음 | 현재 노드 객체 배열. 이후 이벤트 수신 시작 |
| `get_node` | `node_id` | 노드 객체 |
| `write_attribute` | `node_id`, `attribute_path`, `value` | `[{"Path":{"EndpointId","ClusterId","AttributeId"},"Status":0}]` |
| `remove_node` | `node_id` | `null` |
| `open_commissioning_window` | `node_id`, `timeout`(초) | `setup_pin_code`, `setup_manual_code`, `setup_qr_code`, `discriminator`, `vendor_id`, `product_id`, `commissioning_timeout` |
| `commission_on_network` | `setup_pin_code`, `filter_type`(2 = 긴 discriminator), `filter` | 노드 객체 (이 시험에서는 실패 응답만 확인) |
| `parse_onboarding_payload` | `code` | QR 이면 `{"type":"qr","payloads":[…]}`. 기기에 접속하지 않으므로 UI 입력 검사에 사용 가능 |
| `set_wifi_credentials` | `ssid`, `credentials`, 선택 `id` | `{}` (Python 은 `null`) |
| `set_thread_dataset` | `dataset`(16진수), 선택 `id` | `{}` |
| `get_all_credentials` | 없음 | `{"wifi":[{"id","ssid"}],"thread":[{"id"}]}`. 비밀번호는 응답에 없음 |
| `remove_wifi_credentials`, `remove_thread_dataset` | 선택 `id` | `{}` |
| `set_default_fabric_label`, `get_fabric_label` | `label` / 없음 | `null` / `{"fabric_label":"Home"}` |
| `get_matter_fabrics` | `node_id` | fabric 배열 |
| `get_node_ip_addresses` | `node_id` | 주소 문자열 배열 |
| `ping_node` | `node_id` | `{"<주소>": true}`. 약 3초 소요 |
| `interview_node` | `node_id` | `null` |
| `server_info` | 없음 | 서버 정보 |

**이름 붙이기 전용 명령은 없음.** 대신 `write_attribute` 로 기기의 NodeLabel(`0/40/5`)에 쓸 수 있고 한글도 가능. 전원을 껐다 켠 뒤에도 값 유지. (실측) NodeLabel 은 최대 32자이고 endpoint 별 이름은 아니므로, 사용자가 보는 이름은 Alfredo 쪽에도 저장해야 함. (추론)

`subscribe_attribute` 는 `error_code` 9 로 거부. 서버가 모든 attribute 를 알아서 구독. (실측, 소스)

## 5. 이벤트

원본은 `fixtures/events.json`.

| event | data | 표시 |
|---|---|---|
| `node_added` | 노드 객체 | 실측 |
| `node_updated` | 노드 객체 전체. `available` 변화도 이 이벤트로 전달 | 실측 |
| `node_removed` | `node_id` 숫자 하나 | 실측 |
| `attribute_updated` | `[node_id, "1/6/0", 값]` 배열 | 실측 |
| `node_event` | `node_id`, `endpoint_id`, `cluster_id`, `event_id`, `event_number`, `priority`, `timestamp`(ms), `timestamp_type`, `data` | 실측 |
| `server_info_updated` | 서버 정보 | 실측 |
| `server_shutdown` | 수신 확인. data 는 문서상 `{}` | 실측, data 는 소스 |
| `endpoint_added`, `endpoint_removed` | `{"node_id","endpoint_id"}` (브리지) | 소스 |

등록할 때는 `node_added` 직후 같은 노드의 `node_updated` 가 한 번 더 옴 (실측)

### 5.1 얼마나 빨리 오는가

호스트의 클라이언트에서 잰 시간. 기기와 서버가 같은 Docker 네트워크에 있어 Wi-Fi 나 Thread 지연은 포함되지 않음. 실제 기기에서는 더 느림.

| 구간 | 중앙값 | 범위 | 횟수 |
|---|---|---|---|
| 명령 전송 → 응답 (matter.js 플러그) | 14ms | 9~20ms | 30 |
| 명령 전송 → `attribute_updated` (matter.js 플러그) | 69ms | 62~81ms | 30 |
| 명령 전송 → `attribute_updated` (CHIP 조명) | 12ms | 7~30ms | 30 |
| 기기 값 변경 → `attribute_updated` (matter.js 센서) | 65ms | 54~75ms | 30 |

놓친 이벤트는 없음. 서버를 그대로 두고 기기만 CHIP 조명으로 바꾸면 12ms 로 줄어드므로, matter.js 기기의 약 50ms 는 기기 쪽이 보고를 모으는 시간으로 보임. (추론)

값이 빠르게 바뀌면 중간값은 합쳐짐. 온도를 연달아 20번 바꿨을 때 받은 것은 마지막 값 하나뿐. (실측)

### 5.2 기기가 꺼지고 켜질 때

| 상황 | 관찰 (각 1회) |
|---|---|
| 꺼진 뒤 명령을 보냄 | 25초에 `node_updated` (`available: false`) |
| 꺼진 뒤 아무것도 안 함 | 102초에 `available: false`. 서버 로그의 구독 제한 시간은 111~113초 |
| 다시 켬 | 약 1초 뒤 `available: true` |

서버가 재시작하면 `start_listening` 결과의 노드가 모두 `available: false` 로 시작하고, 같은 네트워크에서는 수십 ms 뒤 `node_updated` 로 바뀜. (실측) 꺼져 있던 동안 바뀐 값은 `attribute_updated` 가 아니라 이 `node_updated` 안에 담김. (소스)

## 6. 오류

원본은 `fixtures/errors.json` (요청, 걸린 시간, 응답).

| 상황 | error_code | 나머지 필드 |
|---|---|---|
| 없는 노드 | 5 | `Node 999 does not exist` (Python 은 3) |
| 꺼진 기기에 명령 | 0 | 직후에는 15초 뒤 `Peer did not acknowledge our message…`, `available: false` 가 된 뒤에는 79~90초 뒤 `Operation aborted` |
| 코드 형식·체크섬 오류 | 8 | `reason: "invalid-payload"` (Python 은 1) |
| 그 코드의 기기가 없음 | 1 | `reason: "not-discovered"` |
| 비밀번호가 다른 코드 | 1 | `reason: "passcode-mismatch"`. 제한 시간을 다 쓴 뒤에야 응답 |
| 기기는 보이지만 연결 실패 | 1 | `reason: "timeout"` |
| 시험용 인증서 기기 | 1 | `reason: "attestation-rejected"` |
| 없는 endpoint, cluster, 기기 명령, 필수 필드 빠짐 | 8 | 이유는 `details` 에 표시 |
| 기기가 명령을 거부 (PIN 없이 잠금 해제) | 0 | `status: 1` (Matter 상태 코드) |
| 없는 attribute 읽기 | 7 | `Failed to read attribute: no values returned` |
| `node_id` 빠짐 | 0 | `Cannot convert undefined to a BigInt` |
| 모르는 서버 명령 | 9 | `Unknown command: fly` |

`write_attribute` 가 기기에서 거부되면 **오류가 아니라 성공 응답의 `Status`** 로 표시. 범위 밖 값은 135, 읽기 전용은 136. (실측)

문서의 전체 목록: 0 UnknownError, 1 NodeCommissionFailed, 2 NodeInterviewFailed, 3 NodeNotReady, 4 NodeNotResolving, 5 NodeNotExists, 6 VersionMismatch, 7 SDKStackError, 8 InvalidArguments, 9 InvalidCommand, 10 UpdateCheckError, 11 UpdateError, 100~106 ICD·OTA·카메라용. (소스) 코드에서 3 과 4 는 정의만 있고 던지는 곳은 찾지 못함. 따라서 "기기가 꺼짐" 을 3 이나 4 로 판별하면 안 됨. (소스, 실측과 일치)

등록 실패는 `reason` 으로 분기. 그 밖의 `reason` 값은 `other`. (소스)

## 7. Go 클라이언트가 알아야 할 함정

1. **꺼진 기기에 보낸 명령이 나중에 실행됨.** `available: false` 인 플러그에 `On` 을 보내고 5초 뒤 전원을 켜자 명령이 성공하고 플러그가 켜짐. 기다리는 시간은 최대 약 90초. 클라이언트가 먼저 제한 시간을 넘겨 포기해도 서버는 계속 시도할 것으로 보임(추론). 잠금 해제 같은 명령은 보내기 전에 `available` 을 확인하고 `false` 면 보내지 말아야 함
2. 1번의 확인만으로는 부족. 꺼진 기기도 최대 약 2분 동안 `available: true` 로 표시. 이때 명령은 약 15초 뒤 실패. `interaction_timeout_ms: 500` 을 줘도 12초 소요
3. **큰 정수.** `compressed_fabric_id` 가 `10487776089427418670` 인 사례가 있음. Go `int64` 로는 디코딩이 실패하고 `map[string]any` 로는 값이 깨지므로 `uint64` 로 받아야 함. (Go 1.27.5 로 실측) `node_id`, `fabric_id`, `event_number` 도 `uint64` 사용. 브라우저 JSON 으로 넘길 때는 문자열로 변환
4. **큰 메시지.** 기기 5개의 `get_nodes` 가 약 34KB. 기기당 4~9KB. 읽기 한도가 32KiB 인 Go WebSocket 라이브러리는 한도를 올려야 함
5. **시각에 시간대가 없음.** `date_commissioned` 는 서버의 로컬 시각. 호스트에서는 KST, 컨테이너에서는 UTC 로 옴. 등록 시각은 Alfredo 가 따로 기록하는 편이 나음
6. **`node_id` 는 1, 2, 3 으로 이어지지 않음.** 실패한 등록도 번호를 사용. 지운 기기를 다시 등록하면 새 번호 부여
7. **등록 제한 시간.** 기본 탐색 시간은 3분. 비밀번호가 틀려도 끝까지 기다리므로 `discovery_timeout_s` 지정 필요. 이 값은 탐색과 PASE 에만 걸리므로 클라이언트 제한 시간은 더 길게 설정
8. **`discover` 에 이미 등록한 기기가 섞일 수 있음.** CHIP 조명은 등록하고 몇 분이 지나도 `commissioning_mode: 1` 로 표시. 기기는 로그상 `cm=0` 으로 광고 중인 상태. `host_name` 은 항상 `000000000000` 이라 식별에 쓸 수 없음. 기기 구분에는 `instance_name` 사용
9. **`payload` 의 필수 필드는 모두 채워야 함.** `MoveToLevel` 에 `transitionTime` 을 빼면 거부
10. **경로를 서버가 걸러 주지 않음.** `attribute_path: "x"` 의 결과는 오류가 아니라 노드의 전체 attribute
11. **꺼진 기기를 지우면** 15초 뒤 성공하지만 기기에는 등록 정보가 남음. 다시 등록하려면 기기를 공장 초기화해야 하므로, 등록 해제 화면에 안내 필요
12. 바이트 값은 base64 문자열, 구조체는 `{"0":…,"1":…}` 처럼 태그 번호를 키로 하는 객체. `node_event` 의 `data` 와 명령 응답은 이름(camelCase)이 키

## 8. 기기 종류별 attribute path 와 명령

기기 종류는 `<endpoint>/29/0` (DeviceTypeList) 의 `"0"` 값으로 판별. endpoint 0 은 기기 자체(22 Root Node). endpoint 번호를 1 로 고정하면 안 됨. 시험한 센서는 온도가 2, 습도가 3 에 위치. 아래 E 는 endpoint 번호.

공통: 제조사 `0/40/1`, 제품명 `0/40/3`, 이름 `0/40/5`(쓰기 가능).

아래 값은 모두 실제로 읽은 것이고 명령도 직접 실행해 확인. 단위와 열거값의 뜻은 Matter 규격에서 가져온 것.

| 기기 (device type) | 읽을 경로 | 명령 (cluster) |
|---|---|---|
| 색온도·색 조명 (268) | 켜짐 `E/6/0`, 밝기 `E/8/0` (최소 `E/8/2`, 최대 `E/8/3`), 색조 `E/768/0`, 채도 `E/768/1`, 색온도(mired) `E/768/7`, 색온도 범위 `E/768/16395`~`16396`, 현재 색 방식 `E/768/8`, 지원 기능 `E/768/16394` | 6: `On` `Off` `Toggle`. 8: `MoveToLevelWithOnOff` `{level, transitionTime, optionsMask, optionsOverride}`. 768: `MoveToHueAndSaturation` `{hue, saturation, …}`, `MoveToColorTemperature` `{colorTemperatureMireds, …}` (… 는 위와 같은 세 필드) |
| 플러그 (266) | 켜짐 `E/6/0` | 6: `On` `Off` `Toggle` |
| 도어락 (10) | 상태 `E/257/0` (1 잠김, 2 풀림, 3 래치까지 풀림), 원격 조작에 PIN 필요 여부 `E/257/51` | 257: `LockDoor`, `UnlockDoor` `{}` 또는 `{"PINCode":"<base64>"}` |
| 온도조절기 (769) | 현재 온도 `E/513/0`, 난방 목표 `E/513/18`, 냉방 목표 `E/513/17`, 모드 `E/513/28`, 목표 범위 `E/513/21`~`24` | `write_attribute` 로 `E/513/18`, `E/513/17`, `E/513/28`. 513: `SetpointRaiseLower` `{mode, amount}` |
| 접촉 센서 (21) | `E/69/0` (true 가 닿음 = 닫힘) | 없음 |
| 온도 센서 (770) | `E/1026/0` (0.01도 단위) | 없음 |
| 습도 센서 (775) | `E/1029/0` (0.01% 단위) | 없음 |

- 도어락의 두 명령은 시간 제한 요청이어야 하는 명령이지만 `timed_request_timeout_ms` 를 주지 않아도 서버가 처리 (실측)
- CHIP 도어락은 해제할 때 3 을 거쳐 2 로 바뀜. UI 는 3 도 풀림으로 다뤄야 함. (실측)
- 온도조절기는 난방 목표를 직접 쓰는 것과 `SetpointRaiseLower` 모두 가능. `amount` 는 0.1도 단위라 5 를 주면 21.50 이 22.00 으로 바뀜. (실측)
- `SetCredential` 처럼 응답이 있는 명령의 결과는 `{"status":0,"userIndex":null,"nextCredentialIndex":2}` 형태 (실측)

## 9. 실행 방법 1: macOS 호스트의 Node

Node 26.14.0, 빈 폴더에서 실행. 설치는 17초, `node_modules` 는 204MB.

```bash
npm install matter-server@1.6.2
./node_modules/.bin/matter-server --port 25590 --listen-address 127.0.0.1 \
  --primary-interface en0 --storage-path ./data --enable-test-net-dcl
```

`--enable-test-net-dcl` 은 가상 기기처럼 시험용 인증서를 쓰는 기기를 받을 때만 필요. 없으면 `attestation-rejected` 로 거부. (실측)

동작한 것:

- 서버 기동. 프로세스 시작에서 대기 로그까지 약 1.5초 (첫 실행 1회). 기동 직후 RSS 약 260MB
- 같은 호스트의 matter.js 가상 플러그 탐색, 등록, 조작과 이벤트 수신
- `No route to host` 는 발생하지 않음. 시험에 쓴 터미널의 Node 는 LAN 게이트웨이로 TCP 접속과 UDP 전송이 가능한 상태. 다른 터미널이나 launchd 로 띄우면 권한이 다를 수 있음

주의할 것:

- `--primary-interface` 를 빼면 VPN 같은 `utun` 인터페이스 주소까지 시도. 주소가 16개로 늘고 등록에 36초 소요. `en0` 으로 정하자 주소 2개, 6.3초로 감소
- npm 이 BLE 와 USB 관련 패키지 5개의 설치 스크립트를 실행하지 않음. 블루투스를 쓰지 않는 범위에서는 문제 없음

확인하지 못한 것: LAN 에 있는 **실제 기기** 와의 통신, macOS 블루투스 등록(`--bluetooth-adapter`). Wi-Fi 에 아직 붙지 않은 새 기기를 직접 등록하려면 블루투스 필요. (소스)

## 10. 실행 방법 2: Docker

`fixtures/r2-compose.yml` 로 서버 하나와 가상 기기 다섯을 실행. 이 문서의 fixture 도 이 파일로 만든 것.

```bash
docker compose -f docs/research/fixtures/r2-compose.yml up -d    # ws://localhost:25580/ws
docker compose -f docs/research/fixtures/r2-compose.yml down -v
```

| 항목 | 값 (실측) |
|---|---|
| 이미지 | 압축 125MB, 디스크 591MB, arm64 |
| 기동 (컨테이너 시작 → 대기 로그) | 1.09~1.12초, 3회 |
| 메모리 | 165~197MiB (노드 4~5개) |
| 사용자 | uid 1000, 데이터는 `/data` |

동작한 것: 다섯 기기의 등록, 조작, 이벤트, 삭제, 서버 재시작 뒤 복원

안 된 것과 우회:

- CHIP 앱을 컨테이너마다 나누면 등록 실패. Docker Desktop 컨테이너에는 MAC 이 0 인 터널 인터페이스가 있어서 CHIP 앱이 모두 같은 mDNS 호스트명 `000000000000` 을 광고하고, 서버가 도어락을 찾다가 온도조절기 주소로 접속한 것이 원인. compose 파일은 CHIP 앱들이 네트워크 네임스페이스 하나를 공유하고 `--secured-device-port` 로 포트를 나누게 해서 해결. matter.js 기기에는 이 문제가 없음
- bridge 네트워크이므로 집 안의 실제 기기는 보이지 않음. 문서는 실제 사용에 Linux 의 `--network=host` 를 요구. (소스)

등록 시간은 0.2~6.4초로 들쭉날쭉함(인터페이스 문제가 없을 때). 느린 경우 인증서 검증 단계에서 약 6초를 썼고, 그때 서버 로그에 DCL(인증서 원장) 요청 시간 초과 기록. `--dcl-offline` 으로는 0.4초(1회). 외부 DCL 응답 속도가 좌우하는 것으로 보임. (추론)

## 11. 확인하지 못한 것

- 실제 기기, Thread, 블루투스 등록. 가상 기기로는 자격 증명을 저장하는 것까지만 확인
- 브리지와 `endpoint_added` / `endpoint_removed`
- 다른 컨트롤러가 `open_commissioning_window` 의 코드로 실제 등록하는 것. 코드가 나오는 것까지만 확인
- 며칠 단위의 안정성과 노드가 많을 때의 메모리

## 12. 출처

- 저장소: <https://github.com/matter-js/matterjs-server> 의 `docs/websockets_api.md`, `docs/cli.md`, `docs/os_requirements.md`, `packages/ws-controller/src`
- fixture 목록: `server_info.json`, `discover.json`, `get_nodes.json`, `node_{light,lock,thermostat,sensor,plug}.json`(`get_node` 응답), `events.json`(받은 이벤트에서 종류별로 추림), `errors.json`, `r2-compose.yml`. 안의 IP 와 MAC 은 Docker 가상 네트워크의 것
