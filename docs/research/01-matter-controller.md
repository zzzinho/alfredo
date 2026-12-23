# Go 프로그램이 Matter 컨트롤러가 되는 방법

조사일은 2026-12-23. 링크도 모두 같은 날 확인. 각 주장 끝에 붙은 표시의 뜻은 다음과 같음.

- **실측**: 이 조사에서 직접 실행한 결과
- **문서**: 저장소, 소스, 릴리스 페이지에 적힌 내용
- **추론**: 위 둘에서 끌어낸 판단

최종 선택은 이 문서의 범위 밖. 마지막 절에는 각 선택이 옳으려면 무엇이 참이어야 하는지만 정리.

## 요약

1. 순수 Go 로 가능. `thingfabric/go-fabric` v0.45.0 과 `cybergarage/go-matter` v1.0.1 모두 가상 조명 두 대의 커미셔닝, 켜고 끄기, 읽기, 구독에 성공. (실측)
2. 두 라이브러리의 완성도에는 차이가 있음. go-fabric 은 기본 설정으로 IPv6 mDNS 탐색, QR, 수동 코드, 상시 구독이 모두 동작. go-matter 는 우회 세 가지가 필요. (실측)
3. go-fabric 에서 서버에 직접 영향을 주는 결함 발견. 기기가 재부팅된 뒤 약 100초 동안 "연결됨, 구독 중" 이라고 알리면서 틀린 상태를 제공. 비슷한 시나리오에서 matterjs-server 는 바로 맞는 상태를 제공. (실측)
4. 별도 프로세스 방식에서는 matterjs-server 가 CSA 인증을 받았고 유지보수도 가장 활발. (문서) 대신 Node 프로세스 하나와 약 160 MiB 의 메모리가 추가로 필요. (실측)
5. go-fabric-server 의 WebSocket API 는 matterjs-server 와 동일. 이 API 에 맞춰 Go 코드를 쓰면 뒤의 서버를 바꿀 여지가 남음. (문서, 핵심 명령 다섯 개는 실측)

## 비교표

| 항목 | go-fabric (순수 Go) | cybergarage/go-matter (순수 Go) | matterjs-server (별도 프로세스) | chip-tool (하위 프로세스) | Home Assistant API |
| --- | --- | --- | --- | --- | --- |
| 확인한 버전 | v0.45.0, 2026-12-19 | v1.0.1, 2026-11-23 | 1.6.2, 2026-12-17 | SDK 커밋 `ad9cf715`, 2026-05-20 | 2026.12.3, 2026-12-19 |
| 마지막 커밋 | 2026-12-22 | 2026-12-21 | 2026-12-23 | 2026-12-23 | 2026-12-23 |
| 시작 시점과 주 작성자 | 2026-09, 사람 1명 | 2024-01, 사람 1명 | Open Home Foundation | CSA 회원사들 | Open Home Foundation |
| 별점 | 11 | 50 | 484 | 9049 | 93134 |
| 라이선스 | Apache-2.0 | Apache-2.0 | Apache-2.0 | Apache-2.0 | Apache-2.0 |
| Matter 버전 | 1.6.1 (문서) | 1.5 (문서) | 1.6.1 (문서) | 최신 릴리스 1.6.1 (문서) | 연결한 Matter 서버를 따름 |
| CSA 인증 | 없음, 추구하지 않음 (문서) | 없음 (문서) | 있음 (문서) | 해당 없음, 시험 도구 | 서버 쪽이 인증 |
| PASE 와 CASE | 됨 (실측) | 됨 (실측) | 됨 (실측) | 됨 (실측) | 서버에 맡김 |
| 수동 코드 | 됨 (실측) | 됨 (실측) | 됨 (실측) | 됨 (실측) | 됨 (문서) |
| QR 코드 | 됨 (실측) | CLI 는 거부 (실측), 라이브러리에 파서 있음 (문서) | 됨 (실측) | 됨 (문서) | 됨 (문서) |
| BLE 커미셔닝 | Linux BlueZ, ESPHome 프록시 (문서) | Linux BlueZ, macOS 는 거부될 수 있음 (문서) | 로컬 어댑터와 BLE 프록시 (문서) | 됨 (문서) | 휴대폰 앱이 맡음 (문서) |
| Thread 자격 증명 전달 | 됨 (문서) | 안 됨 (문서) | 됨 (문서) | 됨 (문서) | 됨 (문서) |
| 구독 | 됨 (실측) | 됨 (실측) | 됨 (실측) | 시작은 됨, 이후 갱신 수신은 확인 못 함 (실측) | WebSocket 이벤트 (문서) |
| 기기 두 대 | 됨 (실측) | 됨 (실측) | 됨 (실측) | 확인 안 함 | 됨 (문서) |
| 재시작 뒤 fabric 유지 | 됨, SQLite 파일 하나 (실측) | 됨, JSON 파일 (실측) | 됨, 폴더 (문서) | 됨, ini 파일 (문서) | 서버 쪽이 유지 |
| macOS arm64 | 빌드와 기동, 탐색 명령까지 (실측) | 빌드만, CGO 필요 (실측) | macOS 14 이상 지원 (문서) | 빌드 가능 (문서) | 서버 플랫폼으로 나오지 않음 (문서) |
| Linux amd64 | 정적 빌드 성공, 실행은 안 함 (실측) | 정적 빌드 성공, 실행은 안 함 (실측) | 이미지 제공 (문서) | 직접 빌드하거나 snap 사용 (문서) | 이미지 제공 (문서) |
| 크기 | 시험 서버 35 MB, linux/amd64 (실측) | `matterctl` 15 MB, linux/amd64 (실측) | 이미지 압축 125 MB, 디스크 590 MB (실측) | 바이너리 183 MB, arm64, 디버그 정보 포함 여부 미확인 (실측) | 이미지 압축 692 MB (실측) |
| 메모리 | 36 MB, 기기 2대 (실측) | 재지 않음 | 159-170 MiB, 기기 1-2대 (실측) | 50 MiB, avahi 와 dbus 포함 (실측) | 재지 않음 |
| Alfredo 외 프로세스 | 0 | 0 | 1 | 1, Linux 는 avahi 와 dbus 도 필요 | 2 이상 |

메모리는 측정 방법이 서로 다름. go-fabric 은 프로세스 RSS, 나머지는 `docker stats` 값. 크기 순서만 믿을 수 있음.

## 갈래 1: 순수 Go 라이브러리

### 후보

GitHub 검색과 [pkg.go.dev 검색](https://pkg.go.dev/search?q=matter+commissioning&limit=50)으로 찾은 후보 (문서)

| 저장소 | 마지막 커밋 | 라이선스 | 판단 |
| --- | --- | --- | --- |
| [thingfabric/go-fabric](https://github.com/thingfabric/go-fabric) | 2026-12-22 | Apache-2.0 | 실측 완료. 예전 이름은 SukramJ/go-fabric |
| [cybergarage/go-matter](https://github.com/cybergarage/go-matter) | 2026-12-21 | Apache-2.0 | 실측 완료 |
| [backkem/matter](https://github.com/backkem/matter) | 2026-10-24 | MIT | 컨트롤러로 사용 불가. [`commissioner.go`](https://github.com/backkem/matter/blob/master/pkg/commissioning/commissioner.go) 595-631행의 NOC 설치, 네트워크 설정, CASE 수립이 TODO 상태 |
| [tom-code/gomat](https://github.com/tom-code/gomat) | 2023-12-10 | BSD-2-Clause | 3년째 중단. 커미셔닝과 구독은 된다고 적혀 있음 |
| [codegamc/gomatter](https://github.com/codegamc/gomatter) | 2026-05-05 | BSD-2-Clause | gomat 계열, BLE 없음 |
| [p0fi/matter-cli](https://github.com/p0fi/matter-cli) | 2026-11-19 | MIT | CLI 중심. 시험하지 않음 |
| [duncanite/go-matter](https://github.com/duncanite/go-matter) | 2026-12-23 | MIT | 2026-11 에 시작, 릴리스 없음. 시험하지 않음 |
| [Domktorymysli/vclu-loom](https://github.com/Domktorymysli/vclu-loom) | 2026-12-18 | Apache-2.0 | 2026-12-15 에 시작. 시험하지 않음 |
| [Ownii/go-matter](https://github.com/Ownii/go-matter), [etnz/matter](https://github.com/etnz/matter) | 2026-05, 2026-03 | 불명확, 없음 | 라이선스 때문에 제외 |
| [slepogin/gomatter](https://github.com/slepogin/gomatter), [shabunin/tiny-matter-go](https://github.com/shabunin/tiny-matter-go) | 2026-06, 2026-11 | Apache-2.0 | 기기 쪽 구현 |

[cybergarage/homewire](https://github.com/cybergarage/homewire) 는 go-matter 위에 만든 허브. 웹 UI 와 HTTP API 가 있어 Alfredo 와 목표가 거의 같음. 2026-11-12 에 시작, 별점은 0. (문서) 직접 실행은 하지 않음.

### go-fabric

matter.js 의 동작을 Go 로 옮긴 라이브러리. README 설명으로는 matter.js 의 데이터 모델을 내장하고 테스트도 옮긴 상태. `CGO_ENABLED=0` 으로 빌드 가능. (문서: [README](https://github.com/thingfabric/go-fabric/blob/main/README.md))

상주 서버에 필요한 API 로 `controller.New`, `Pair`, `Nodes` 와 `Registry` 의 `OnNodeChanged`, `OnNodeConnectionStateChanged` 를 제공. 이 API 로 HTTP 서버가 붙은 시험 프로그램을 약 90줄로 작성. (실측)

가장 큰 위험은 세 가지

- **한 사람에게 의존.** 의존성 봇을 뺀 모든 커밋이 한 계정의 것. 저장소 생성일은 2026-09-05. (문서)
- **잦은 API 변경.** 아직 v0 이고, v0.38.2 부터 v0.45.0 까지 6일 동안 여러 번 릴리스. 호환을 깨는 변경은 CHANGELOG 에 적는다는 규칙은 있음. (문서)
- **재부팅한 기기의 상태가 오래 틀림.** 자세한 내용은 아래 실측 4 참고

### cybergarage/go-matter

v1.0 부터 커미셔너 API 에 semver 를 약속. 실제 Wi-Fi 전구 두 대와 Google Home 으로 검증했다는 설명이 있음. (문서: [features.md](https://github.com/cybergarage/go-matter/blob/main/doc/features.md))

실측에서 막힌 곳은 세 군데

- **IPv6 mDNS 질의 없음.** IPv4 와 IPv6 가 모두 있는 인터페이스에서 `224.0.0.251` 로만 질의. 시험 기기는 IPv6 로만 답하기 때문에 30초 뒤 실패. 의존 라이브러리 go-mdns 에서 IPv4 를 끄자 두 기기를 모두 발견. (실측)
- **`matterctl` 의 QR 거부.** README 예제와 같은 `pairing code <node> MT:...` 명령이 `manual pairing code failed checksum validation` 으로 종료. CLI 가 수동 코드 파서만 부르기 때문. main 도 동일. (실측, 문서: [`pairing.go`](https://github.com/cybergarage/go-matter/blob/main/matter/cmd/pairing.go))
- **첫 fabric 신원은 직접 생성 필요.** 없으면 `operational credentials config is required` 로 실패. CLI 에서 신원을 만들어 주는 것은 TUI 뿐. 라이브러리에서는 `GenerateControllerIdentity` 와 `store.CreateFabric` 호출로 생성. (실측)

가장 큰 위험은 Thread 기기를 커미셔닝하지 못한다는 점과 (문서) IPv6 탐색 결함

## 갈래 2: 별도 컨트롤러 프로세스

### matterjs-server

[README](https://github.com/matter-js/matterjs-server) 에 따르면 Matter 1.6.1 지원, CSA 인증 획득, python-matter-server 를 그대로 대체 가능. Go 와는 `ws://<호스트>:5580/ws` 로 JSON 을 주고받는 방식. (문서)

조명 두 대의 커미셔닝, 토글, 상태 이벤트, 읽기 모두 성공. API 스키마 버전은 15. (실측)

가장 큰 위험은 운영할 런타임이 둘이 된다는 점. Go 와 Node 의 수명, 버전, 데이터 폴더를 함께 관리해야 함. 또 이 API 의 주 고객은 Home Assistant. (추론) 서버는 기본으로 모든 인터페이스에 열림. (문서: [docker.md](https://github.com/matter-js/matterjs-server/blob/main/docs/docker.md))

### go-fabric-server

[go-fabric-server](https://github.com/thingfabric/go-fabric-server) v0.21.0 은 같은 WebSocket API 를 제공하는 Go 바이너리. 이미지는 압축 21 MB. `start_listening`, `commission_with_code`, `device_command`, `read_attribute` 와 `attribute_updated` 이벤트의 동작 확인. (실측) 별점은 0, 작성자는 go-fabric 과 동일. (문서)

node ID 는 무작위 64비트 수. JavaScript 의 `JSON.parse` 로 읽으면 값이 뭉개져 `Node ... does not exist` 오류 발생. 웹 UI 로 node ID 를 넘길 때는 문자열로 보내야 함. (실측)

### python-matter-server

지원 종료. 저장소는 보관 상태이고 마지막 릴리스는 2025-12-15 의 8.1.2. README 가 matterjs-server 로 옮기라고 안내. (문서: [README](https://github.com/matter-js/python-matter-server)) 새로 쓸 이유는 없음. (추론)

## 갈래 3: connectedhomeip

### chip-tool

`chip-tool interactive server --port 9002` 로 WebSocket 서버 실행. 평문 명령을 보내면 JSON 으로 응답. 페어링, 읽기, 토글, 구독 시작까지 성공. (실측)

Linux 판에는 avahi 와 dbus 데몬이 필요. 없으면 `DnssdImpl.cpp:341: CHIP Error 0x000000AD: Open file failed` 를 내고 종료. (실측)

가장 큰 위험은 이것이 시험용 도구라는 점. SDK 의 [README](https://github.com/project-chip/connectedhomeip/blob/master/examples/chip-tool/README.md) 는 이를 예제 앱으로 소개하고, 한 번에 기기 하나만 기억한다고 설명. 안정된 API 나 릴리스 바이너리에 대한 약속은 없음. (문서, 뒤 문장은 추론)

### cgo

SDK 의 [컨트롤러 폴더](https://github.com/project-chip/connectedhomeip/tree/master/src/controller)에는 C++ API 와 Java, Python 바인딩이 있고 Go 바인딩은 없음. (문서) 공개된 cgo 래퍼도 검색에서 찾지 못함. (문서)

직접 묶으려면 C++ 콜백을 감싸는 C 계층 작성, macOS 와 Linux 에서 GN 빌드 유지, SDK 릴리스마다 맞추는 작업이 필요. 1인 프로젝트에는 비용이 가장 큼. (추론) 빌드는 해 보지 않음.

## 갈래 4: 기존 허브의 API

Home Assistant 는 [WebSocket API](https://contributors.home-assistant.io/core/internals/websocket-api/) 로 상태 조회, 이벤트 구독, 동작 실행을 제공. (문서) [Matter 통합](https://github.com/home-assistant/core/blob/dev/homeassistant/components/matter/api.py)에는 `matter/commission` 과 `matter/commission_on_network` 명령도 있음. (문서)

그 아래에서는 matterjs-server 가 따로 실행. 공식 지원 환경은 Home Assistant OS 뿐이고 컨테이너 설치는 지원 대상이 아님. (문서: [Matter 통합 문서](https://www.home-assistant.io/integrations/matter/))

가장 큰 위험은 Alfredo 가 다른 제품의 껍데기가 된다는 점. 기기 목록, 자동화, 권한이 이미 Home Assistant 에 있음. (추론) 얻는 것은 Matter 가 아닌 기기까지 함께 다룰 수 있다는 점. (추론)

## 실측 기록

### 환경

- macOS arm64 의 Docker Desktop, IPv6 를 켠 user-defined bridge 네트워크, linux/arm64 컨테이너
- 가상 기기는 `chip-lighting-app` 두 대: discriminator 3840 에 포트 5540, discriminator 1234 에 포트 5541
- 모든 시간은 같은 가상 네트워크에서 잰 값. 실제 Wi-Fi 나 Thread 기기의 시간을 뜻하지 않음

### 함정: 가상 기기를 여러 대 띄울 때

`chip-lighting-app` 은 첫 네트워크 인터페이스의 MAC 으로 mDNS 호스트 이름을 생성. Docker 컨테이너에서는 그것이 MAC 이 0 인 `tunl0`. 그래서 컨테이너가 달라도 모두 `000000000000.local` 을 광고. (호스트 이름은 실측, 만드는 방식은 추론)

나타난 증상 (실측)

- passcode 가 같으면 light1 의 수동 코드로 light2 가 페어링됨
- go-fabric 의 두 번째 페어링이 실패하거나 25초 걸림
- matterjs-server 도 두 번째 페어링이 170초 안에 끝나지 않음

기기들을 한 네트워크 네임스페이스에 넣고 포트를 나누면 해결

```bash
docker run -d --name devnet --network matter-net node:26-alpine sleep infinity
docker run -d --network container:devnet --entrypoint /root/chip-lighting-app $IMG \
  --discriminator 3840 --passcode 20202021 --KVS /tmp/kvs
docker run -d --network container:devnet --entrypoint /root/chip-lighting-app $IMG \
  --discriminator 1234 --passcode 20202022 --secured-device-port 5541 --KVS /tmp/kvs
```

### 1. go-fabric 예제 CLI

`examples/reference-controller` 를 빌드해 실행한 결과. 이때는 두 기기가 아직 다른 컨테이너에 있었고 포트와 passcode 만 다른 상태.

```text
$ refctl pair --code 34970112332 --node-id 101 --label light1 --attestation accept
paired node 101 (0x0000000000000065) as peer1
$ refctl pair --code MT:-24J0KQS02GF0648G00 --node-id 102 --label light2 --attestation accept
paired node 102 (0x0000000000000066) as peer2
(컨트롤러 컨테이너 재시작)
$ refctl nodes
101 (0x0000000000000065) peer1 label="light1" reachable conformance=violated
102 (0x0000000000000066) peer2 label="light2" reachable conformance=violated
```

- 시험 기기는 인증서 종류가 test 라 기본 정책이 거부. `--attestation accept` 필요
- DB 파일은 프로세스 하나만 열 수 있음. 구독 중에 다른 명령을 돌리면 `is locked by another process` 발생. 서버 프로세스 하나가 모든 제어를 맡아야 함

### 2. go-fabric 을 넣은 상주 서버

go-fabric v0.45.0 과 `net/http` 로 `/pair`, `/toggle`, `/nodes` 를 여는 프로그램을 만들어 시험한 결과

```text
pair?code=34970112332&id=101              paired peer1 "TEST_PRODUCT" in 54ms
pair?code=MT:-24J0KQS02GF0648G00&id=102   paired peer2 "TEST_PRODUCT" in 57ms
toggle?node=peer1                         err: <nil> 2.092ms
nodes  [{"conn":"Connected","id":"peer1","on":true,"sub":true},
        {"conn":"Connected","id":"peer2","on":true,"sub":true}]
```

프로세스를 끝내고 다시 띄우자 0.05초 안에 두 기기의 구독 복구. 메모리는 RSS 36 MB.

### 3. go-matter

IPv4 주소를 뺀 컨테이너에서 fabric 신원을 미리 만든 뒤 `matterctl` 을 실행한 결과

```text
$ matterctl pairing code 101 34970112332     exit=0 (5.107s)
$ matterctl pairing code 102 10055012331     exit=0 (5.120s)
(컨테이너 재시작)
$ matterctl onoff on 101 1                   exit=0
$ matterctl onoff read on-off 101 1          on-off true
$ matterctl onoff read on-off 102 1          on-off true
```

한 프로세스 안에서는 토글할 때마다 0.01초 안에 구독 갱신 수신. 다른 `matterctl` 프로세스가 같은 신원으로 토글했을 때는 갱신이 오지 않음. 원인은 확인하지 않음.

### 4. 기기 재부팅 뒤 상태

기기를 재부팅하고 몇 초 뒤 토글을 보낸 결과

| 컨트롤러 | 토글 | 맞는 상태를 보인 시점 |
| --- | --- | --- |
| go-fabric, 기본 설정 | 재부팅 5초 뒤, 성공 | 재부팅 101초 뒤 |
| go-fabric, `MaxIntervalCeiling` 10초 | 재부팅 5초 뒤, 성공 | 재부팅 49초 뒤 |
| matterjs-server 1.6.2 | 재부팅 약 7초 뒤, 성공 | 토글 직후 |

토글로 다시 연결된 go-fabric 의 표시는 `conn=Connected`, `sub=true`. 그러나 기기는 재부팅하면서 구독을 잃었고, go-fabric 이 이를 알아채는 방법은 시간 초과뿐. 기기 로그에는 조명이 꺼졌다고 나오는데 캐시는 켜짐 상태. 토글을 보내지 않은 별도 실행에서도 다시 연결되기까지 99초 소요. (실측, 구독을 잃었다는 설명은 추론)

각 조건은 한 번씩 재현. 우회책 후보는 다음 세 가지. (추론)

- 명령 뒤에 해당 속성 직접 읽기
- `Connected` 로 바뀔 때 다시 구독
- 구독 주기 줄이기

첫째와 둘째는 시험하지 않음

### 5. chip-tool WebSocket

```text
> pairing code 101 34970112332   < []
> onoff read on-off 101 1        < [{"attributeId":0,"clusterId":6,...,"value":false}]
> onoff toggle 101 1             < []
> onoff read on-off 101 1        < [{"attributeId":0,"clusterId":6,...,"value":true}]
```

## 확인하지 못한 것

- **실제 기기.** 모든 실측은 CHIP SDK 의 가상 조명으로 진행. Wi-Fi 전구, Thread 기기, 배터리 기기는 이 조사에서 시험하지 않음. 이후 확인한 기기는 [실제 기기 연결하기](../real-devices.md) 참고
- **BLE 커미셔닝.** 어느 갈래에서도 시험하지 않음. go-fabric 저장소에는 macOS 용 BLE 구현이 없음. (문서) 공장 초기화 상태의 새 기기에는 보통 BLE 가 필요. 다른 허브에 먼저 붙이고 공유 코드로 넘겨받으면 피할 수 있음. (추론)
- **macOS 네이티브 커미셔닝.** go-fabric 바이너리가 뜨고 탐색 명령이 끝나는 것까지만 확인. 그때 찾은 기기는 없음
- **linux/amd64 실행.** 빌드만 확인
- **며칠 이상 도는 안정성, 기기 수십 대**
- **다른 fabric 과의 공유.** Apple Home 이 연 공유 창으로 붙는지 시험하지 않음
- **go-fabric 재부팅 문제가 원 저장소에 알려져 있는지.** 등록된 이슈를 찾지 못했고, 신고하지도 않음

## 각 선택이 옳으려면

- **go-fabric 을 라이브러리로 넣기**: 재부팅 뒤 상태 문제를 우회할 수 있고, 한 사람이 만든 v0 라이브러리를 버전 고정으로 쓰거나 직접 고칠 생각이 있어야 함. 새 기기는 다른 허브에서 공유받거나 Linux BLE 로 붙일 수 있어야 함
- **go-matter 를 라이브러리로 넣기**: Thread 기기를 직접 커미셔닝할 일이 없고, IPv6 mDNS 탐색을 직접 채워 넣을 수 있어야 함. 안정된 v1 API 가 기능 범위보다 중요한 것도 조건
- **matterjs-server 에 붙기**: Node 컨테이너 하나를 더 운영해도 괜찮고, "Go 기반" 이 Alfredo 자신의 코드에만 걸리는 조건이어야 함. 인증받은 구현과 검증된 재연결이 단일 바이너리보다 중요한 것도 조건
- **WebSocket API 를 경계로 두기**: matterjs-server 로 시작해 나중에 go-fabric-server 로 바꿀 가능성에 값어치가 있어야 함. 두 서버의 API 가 계속 맞는 것도 조건
- **chip-tool 을 부리기**: PoC 나 시험용이고 오래 쓸 생각이 없는 경우
- **cgo 로 묶기**: 다른 갈래가 모두 막히고, SDK 의 C++ 빌드를 계속 돌볼 수 있는 경우
- **Home Assistant API 를 부르기**: 이미 Home Assistant 를 쓰거나 쓸 생각이 있고, Alfredo 가 Matter 를 직접 다루지 않아도 되는 경우
