# Go 프로그램이 Matter 컨트롤러가 되는 방법

조사일은 2026-12-23 이다. 링크는 모두 이날 확인했다. 각 주장 끝의 표시는 다음을 뜻한다.

- **실측**: 이 조사에서 직접 실행한 결과
- **문서**: 저장소, 소스, 릴리스 페이지에 적힌 내용
- **추론**: 위 둘에서 끌어낸 판단

최종 선택은 하지 않는다. 마지막 절에 각 선택이 옳으려면 무엇이 참이어야 하는지 적는다.

## 요약

1. 순수 Go 로 된다. `thingfabric/go-fabric` v0.45.0 과 `cybergarage/go-matter` v1.0.1 모두 가상 조명 두 대를 커미셔닝하고, 켜고 끄고, 읽고, 구독했다. (실측)
2. 두 라이브러리의 완성도는 다르다. go-fabric 은 기본 설정으로 IPv6 mDNS 탐색, QR, 수동 코드, 상시 구독이 됐다. go-matter 는 우회 세 가지가 필요했다. (실측)
3. go-fabric 에는 서버에 직접 영향을 주는 결함이 보였다. 기기가 재부팅된 뒤 약 100초 동안 "연결됨, 구독 중" 이라고 말하면서 틀린 상태를 준다. 비슷한 시나리오에서 matterjs-server 는 바로 맞는 상태를 냈다. (실측)
4. 별도 프로세스 방식에서는 matterjs-server 가 CSA 인증을 받았고 유지보수가 가장 활발하다. (문서) 대신 Node 프로세스 하나와 약 160 MiB 의 메모리가 더 든다. (실측)
5. go-fabric-server 는 matterjs-server 와 같은 WebSocket API 를 쓴다. 이 API 에 맞춰 Go 코드를 쓰면 뒤의 서버를 바꿀 여지가 남는다. (문서, 핵심 명령 다섯 개는 실측)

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

메모리는 측정 방법이 다르다. go-fabric 은 프로세스 RSS 이고 나머지는 `docker stats` 값이다. 크기 순서만 믿는다.

## 갈래 1: 순수 Go 라이브러리

### 후보

GitHub 검색과 [pkg.go.dev 검색](https://pkg.go.dev/search?q=matter+commissioning&limit=50)으로 찾았다. (문서)

| 저장소 | 마지막 커밋 | 라이선스 | 판단 |
| --- | --- | --- | --- |
| [thingfabric/go-fabric](https://github.com/thingfabric/go-fabric) | 2026-12-22 | Apache-2.0 | 실측했다. 예전 이름은 SukramJ/go-fabric |
| [cybergarage/go-matter](https://github.com/cybergarage/go-matter) | 2026-12-21 | Apache-2.0 | 실측했다 |
| [backkem/matter](https://github.com/backkem/matter) | 2026-10-24 | MIT | 컨트롤러로 못 쓴다. [`commissioner.go`](https://github.com/backkem/matter/blob/master/pkg/commissioning/commissioner.go) 595-631행의 NOC 설치, 네트워크 설정, CASE 수립이 TODO 다 |
| [tom-code/gomat](https://github.com/tom-code/gomat) | 2023-12-10 | BSD-2-Clause | 3년째 멈췄다. 커미셔닝과 구독은 된다고 적혀 있다 |
| [codegamc/gomatter](https://github.com/codegamc/gomatter) | 2026-05-05 | BSD-2-Clause | gomat 계열이고 BLE 가 없다 |
| [p0fi/matter-cli](https://github.com/p0fi/matter-cli) | 2026-11-19 | MIT | CLI 중심이다. 시험하지 않았다 |
| [duncanite/go-matter](https://github.com/duncanite/go-matter) | 2026-12-23 | MIT | 2026-11 에 시작했고 릴리스가 없다. 시험하지 않았다 |
| [Domktorymysli/vclu-loom](https://github.com/Domktorymysli/vclu-loom) | 2026-12-18 | Apache-2.0 | 2026-12-15 에 시작했다. 시험하지 않았다 |
| [Ownii/go-matter](https://github.com/Ownii/go-matter), [etnz/matter](https://github.com/etnz/matter) | 2026-05, 2026-03 | 불명확, 없음 | 라이선스 때문에 제외한다 |
| [slepogin/gomatter](https://github.com/slepogin/gomatter), [shabunin/tiny-matter-go](https://github.com/shabunin/tiny-matter-go) | 2026-06, 2026-11 | Apache-2.0 | 기기 쪽 구현이다 |

[cybergarage/homewire](https://github.com/cybergarage/homewire) 는 go-matter 위에 만든 허브다. 웹 UI 와 HTTP API 가 있어 Alfredo 와 목표가 거의 같다. 2026-11-12 에 시작했고 별점은 0 이다. (문서) 실행해 보지는 않았다.

### go-fabric

matter.js 의 동작을 Go 로 옮긴 라이브러리다. matter.js 의 데이터 모델을 내장하고 테스트도 옮겼다고 밝힌다. `CGO_ENABLED=0` 으로 빌드된다. (문서: [README](https://github.com/thingfabric/go-fabric/blob/main/README.md))

상주 서버에 필요한 API 가 있다. `controller.New`, `Pair`, `Nodes` 와 `Registry` 의 `OnNodeChanged`, `OnNodeConnectionStateChanged` 다. 이 API 로 HTTP 서버가 붙은 시험 프로그램을 약 90줄로 만들었다. (실측)

가장 큰 위험은 세 가지다.

- **한 사람에게 달려 있다.** 커밋은 의존성 봇을 빼면 모두 한 계정 것이다. 저장소는 2026-09-05 에 생겼다. (문서)
- **API 가 자주 바뀐다.** v0 이고, v0.38.2 부터 v0.45.0 까지 6일 동안 여러 번 릴리스했다. 호환을 깨는 변경은 CHANGELOG 에 적는다는 규칙은 있다. (문서)
- **재부팅한 기기의 상태가 오래 틀린다.** 아래 실측 4 에 적는다.

### cybergarage/go-matter

v1.0 부터 커미셔너 API 에 semver 를 약속한다. 실제 Wi-Fi 전구 두 대와 Google Home 으로 검증했다고 적혀 있다. (문서: [features.md](https://github.com/cybergarage/go-matter/blob/main/doc/features.md))

실측에서 막힌 곳은 셋이다.

- **IPv6 mDNS 로 묻지 않는다.** IPv4 와 IPv6 가 모두 있는 인터페이스에서 `224.0.0.251` 로만 질의했다. 시험 기기는 IPv6 로만 답해 30초 뒤 실패했다. 의존 라이브러리 go-mdns 에서 IPv4 를 끄면 두 기기를 모두 찾았다. (실측)
- **`matterctl` 이 QR 을 거부한다.** README 예제와 같은 `pairing code <node> MT:...` 명령이 `manual pairing code failed checksum validation` 으로 끝난다. CLI 가 수동 코드 파서만 부르기 때문이다. main 도 같다. (실측, 문서: [`pairing.go`](https://github.com/cybergarage/go-matter/blob/main/matter/cmd/pairing.go))
- **첫 fabric 신원을 직접 만들어야 한다.** 없으면 `operational credentials config is required` 로 실패한다. CLI 에서는 TUI 만 만들어 준다. 라이브러리에서는 `GenerateControllerIdentity` 와 `store.CreateFabric` 을 부른다. (실측)

가장 큰 위험은 Thread 기기를 커미셔닝하지 못한다는 점과 (문서) IPv6 탐색 결함이다.

## 갈래 2: 별도 컨트롤러 프로세스

### matterjs-server

[README](https://github.com/matter-js/matterjs-server) 에 따르면 Matter 1.6.1 을 지원하고, CSA 인증을 받았고, python-matter-server 를 그대로 대체한다. Go 는 `ws://<호스트>:5580/ws` 로 JSON 을 주고받는다. (문서)

조명 두 대의 커미셔닝, 토글, 상태 이벤트, 읽기가 모두 됐다. API 스키마 버전은 15 다. (실측)

가장 큰 위험은 운영할 런타임이 둘이 된다는 것이다. Go 와 Node 의 수명, 버전, 데이터 폴더를 함께 관리해야 한다. 또 이 API 의 주 고객은 Home Assistant 다. (추론) 서버는 기본으로 모든 인터페이스에 열린다. (문서: [docker.md](https://github.com/matter-js/matterjs-server/blob/main/docs/docker.md))

### go-fabric-server

[go-fabric-server](https://github.com/thingfabric/go-fabric-server) v0.21.0 은 같은 WebSocket API 를 Go 바이너리로 준다. 이미지는 압축 21 MB 다. `start_listening`, `commission_with_code`, `device_command`, `read_attribute` 와 `attribute_updated` 이벤트를 확인했다. (실측) 별점은 0 이고 작성자는 go-fabric 과 같다. (문서)

node ID 는 무작위 64비트 수다. JavaScript 의 `JSON.parse` 로 읽으면 값이 뭉개져 `Node ... does not exist` 오류가 난다. 웹 UI 로 node ID 를 넘길 때는 문자열로 보낸다. (실측)

### python-matter-server

지원이 끝났다. 저장소는 보관 상태이고 마지막 릴리스는 2025-12-15 의 8.1.2 다. README 가 matterjs-server 로 옮기라고 안내한다. (문서: [README](https://github.com/matter-js/python-matter-server)) 새로 쓸 이유가 없다. (추론)

## 갈래 3: connectedhomeip

### chip-tool

`chip-tool interactive server --port 9002` 는 WebSocket 서버를 띄운다. 평문 명령을 보내면 JSON 이 온다. 페어링, 읽기, 토글, 구독 시작이 됐다. (실측)

Linux 판은 avahi 와 dbus 데몬이 있어야 한다. 없으면 `DnssdImpl.cpp:341: CHIP Error 0x000000AD: Open file failed` 를 내고 끝난다. (실측)

가장 큰 위험은 이것이 시험용 도구라는 점이다. SDK 의 [README](https://github.com/project-chip/connectedhomeip/blob/master/examples/chip-tool/README.md) 는 이를 예제 앱으로 소개하고, 한 번에 기기 하나만 기억한다고 적는다. 안정된 API 나 릴리스 바이너리를 약속하지 않는다. (문서, 뒤 문장은 추론)

### cgo

SDK 의 [컨트롤러 폴더](https://github.com/project-chip/connectedhomeip/tree/master/src/controller)에는 C++ API 와 Java, Python 바인딩이 있다. Go 바인딩은 없다. (문서) 공개된 cgo 래퍼도 검색에서 찾지 못했다. (문서)

직접 묶으려면 C++ 콜백을 감싸는 C 계층을 쓰고, GN 빌드를 macOS 와 Linux 에서 유지하고, SDK 릴리스마다 맞춰야 한다. 1인 프로젝트에는 비용이 가장 크다. (추론) 빌드는 해 보지 않았다.

## 갈래 4: 기존 허브의 API

Home Assistant 는 [WebSocket API](https://contributors.home-assistant.io/core/internals/websocket-api/) 로 상태 조회, 이벤트 구독, 동작 실행을 준다. (문서) [Matter 통합](https://github.com/home-assistant/core/blob/dev/homeassistant/components/matter/api.py)에는 `matter/commission` 과 `matter/commission_on_network` 명령도 있다. (문서)

그 아래에서는 matterjs-server 가 따로 돈다. 공식 지원 환경은 Home Assistant OS 뿐이고 컨테이너 설치는 지원 대상이 아니다. (문서: [Matter 통합 문서](https://www.home-assistant.io/integrations/matter/))

가장 큰 위험은 Alfredo 가 다른 제품의 껍데기가 된다는 점이다. 기기 목록, 자동화, 권한이 이미 Home Assistant 에 있다. (추론) 얻는 것은 Matter 가 아닌 기기까지 함께 다룬다는 점이다. (추론)

## 실측 기록

### 환경

- macOS arm64 의 Docker Desktop, IPv6 를 켠 user-defined bridge 네트워크, linux/arm64 컨테이너
- 가상 기기는 `chip-lighting-app` 두 대: discriminator 3840 에 포트 5540, discriminator 1234 에 포트 5541
- 모든 시간은 같은 가상 네트워크에서 잰 값이다. 실제 Wi-Fi 나 Thread 기기의 시간을 뜻하지 않는다

### 함정: 가상 기기를 여러 대 띄울 때

`chip-lighting-app` 은 첫 네트워크 인터페이스의 MAC 으로 mDNS 호스트 이름을 만든다. Docker 컨테이너에서는 그것이 MAC 이 0 인 `tunl0` 이다. 그래서 컨테이너가 달라도 모두 `000000000000.local` 을 광고한다. (호스트 이름은 실측, 만드는 방식은 추론)

증상은 이랬다. (실측)

- passcode 가 같으면 light1 의 수동 코드로 light2 가 페어링됐다.
- go-fabric 의 두 번째 페어링이 실패하거나 25초 걸렸다.
- matterjs-server 도 두 번째 페어링이 170초 안에 끝나지 않았다.

기기들을 한 네트워크 네임스페이스에 넣고 포트를 나누면 사라진다.

```bash
docker run -d --name devnet --network matter-net node:26-alpine sleep infinity
docker run -d --network container:devnet --entrypoint /root/chip-lighting-app $IMG \
  --discriminator 3840 --passcode 20202021 --KVS /tmp/kvs
docker run -d --network container:devnet --entrypoint /root/chip-lighting-app $IMG \
  --discriminator 1234 --passcode 20202022 --secured-device-port 5541 --KVS /tmp/kvs
```

### 1. go-fabric 예제 CLI

`examples/reference-controller` 를 빌드해 돌렸다. 이때는 두 기기가 아직 다른 컨테이너에 있었고 포트와 passcode 만 달랐다.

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

- 시험 기기는 인증서 종류가 test 라 기본 정책이 거부한다. `--attestation accept` 가 필요하다.
- DB 파일은 프로세스 하나만 연다. 구독 중에 다른 명령을 돌리면 `is locked by another process` 가 난다. 서버 프로세스 하나가 모든 제어를 맡아야 한다.

### 2. go-fabric 을 넣은 상주 서버

go-fabric v0.45.0 과 `net/http` 로 `/pair`, `/toggle`, `/nodes` 를 여는 프로그램을 만들었다.

```text
pair?code=34970112332&id=101              paired peer1 "TEST_PRODUCT" in 54ms
pair?code=MT:-24J0KQS02GF0648G00&id=102   paired peer2 "TEST_PRODUCT" in 57ms
toggle?node=peer1                         err: <nil> 2.092ms
nodes  [{"conn":"Connected","id":"peer1","on":true,"sub":true},
        {"conn":"Connected","id":"peer2","on":true,"sub":true}]
```

프로세스를 끝내고 다시 띄우면 0.05초 안에 두 기기의 구독이 돌아왔다. 메모리는 RSS 36 MB 였다.

### 3. go-matter

IPv4 주소를 뺀 컨테이너에서 fabric 신원을 미리 만든 뒤 `matterctl` 을 돌렸다.

```text
$ matterctl pairing code 101 34970112332     exit=0 (5.107s)
$ matterctl pairing code 102 10055012331     exit=0 (5.120s)
(컨테이너 재시작)
$ matterctl onoff on 101 1                   exit=0
$ matterctl onoff read on-off 101 1          on-off true
$ matterctl onoff read on-off 102 1          on-off true
```

구독은 한 프로세스 안에서 토글할 때마다 0.01초 안에 갱신을 받았다. 다른 `matterctl` 프로세스가 같은 신원으로 토글했을 때는 갱신이 오지 않았다. 원인은 확인하지 않았다.

### 4. 기기 재부팅 뒤 상태

기기를 재부팅하고 몇 초 뒤 토글을 보냈다.

| 컨트롤러 | 토글 | 맞는 상태를 보인 시점 |
| --- | --- | --- |
| go-fabric, 기본 설정 | 재부팅 5초 뒤, 성공 | 재부팅 101초 뒤 |
| go-fabric, `MaxIntervalCeiling` 10초 | 재부팅 5초 뒤, 성공 | 재부팅 49초 뒤 |
| matterjs-server 1.6.2 | 재부팅 약 7초 뒤, 성공 | 토글 직후 |

go-fabric 은 토글로 다시 연결되면 `conn=Connected`, `sub=true` 라고 말한다. 그러나 기기는 재부팅하면서 구독을 잃었고, go-fabric 은 이를 시간 초과로만 알아챈다. 기기 로그에는 조명이 꺼졌다고 나오는데 캐시는 켜짐이었다. 토글을 보내지 않은 별도 실행에서도 다시 연결되기까지 99초 걸렸다. (실측, 구독을 잃었다는 설명은 추론)

각 조건은 한 번씩 재현했다. 우회책 후보는 셋이다. (추론)

- 명령 뒤에 해당 속성을 직접 읽는다.
- `Connected` 로 바뀔 때 다시 구독한다.
- 구독 주기를 줄인다.

첫째와 둘째는 시험하지 않았다.

### 5. chip-tool WebSocket

```text
> pairing code 101 34970112332   < []
> onoff read on-off 101 1        < [{"attributeId":0,"clusterId":6,...,"value":false}]
> onoff toggle 101 1             < []
> onoff read on-off 101 1        < [{"attributeId":0,"clusterId":6,...,"value":true}]
```

## 확인하지 못한 것

- **실제 기기.** 모든 실측은 CHIP SDK 의 가상 조명 하나로 했다. Wi-Fi 전구, Thread 기기, 배터리 기기는 시험하지 않았다.
- **BLE 커미셔닝.** 어느 갈래에서도 돌리지 않았다. go-fabric 저장소에는 macOS 용 BLE 구현이 없다. (문서) 공장 초기화 상태의 새 기기는 보통 BLE 가 필요하다. 다른 허브에 먼저 붙이고 공유 코드로 넘겨받으면 피할 수 있다. (추론)
- **macOS 네이티브 커미셔닝.** go-fabric 바이너리가 뜨고 탐색 명령이 끝나는 것까지만 봤다. 그때 찾은 기기는 없었다.
- **linux/amd64 실행.** 빌드만 했다.
- **며칠 이상 도는 안정성, 기기 수십 대.**
- **다른 fabric 과의 공유.** Apple Home 이 연 공유 창으로 붙는지 시험하지 않았다.
- **go-fabric 재부팅 문제의 상류 상태.** 이슈로 등록돼 있는지 찾지 못했다. 신고하지도 않았다.

## 각 선택이 옳으려면

- **go-fabric 을 라이브러리로 넣기**: 재부팅 뒤 상태 문제를 우회할 수 있고, 한 사람이 만든 v0 라이브러리를 버전 고정으로 쓰거나 직접 고칠 생각이 있어야 한다. 새 기기는 다른 허브에서 공유받거나 Linux BLE 로 붙일 수 있어야 한다.
- **go-matter 를 라이브러리로 넣기**: Thread 기기를 직접 커미셔닝할 일이 없고, IPv6 mDNS 탐색을 직접 채워 넣을 수 있어야 한다. 안정된 v1 API 가 기능 범위보다 중요해야 한다.
- **matterjs-server 에 붙기**: Node 컨테이너 하나를 더 운영해도 괜찮고, "Go 기반" 이 Alfredo 자신의 코드에만 걸리는 조건이어야 한다. 인증받은 구현과 검증된 재연결이 단일 바이너리보다 중요해야 한다.
- **WebSocket API 를 경계로 두기**: matterjs-server 로 시작해 나중에 go-fabric-server 로 바꿀 가능성에 값어치가 있어야 한다. 두 서버의 API 가 계속 맞아야 한다.
- **chip-tool 을 부리기**: PoC 나 시험용이고 오래 쓸 생각이 없어야 한다.
- **cgo 로 묶기**: 다른 갈래가 모두 막히고, SDK 의 C++ 빌드를 계속 돌볼 수 있어야 한다.
- **Home Assistant API 를 부르기**: 이미 Home Assistant 를 쓰거나 쓸 생각이 있고, Alfredo 가 Matter 를 직접 다루지 않아도 되어야 한다.
