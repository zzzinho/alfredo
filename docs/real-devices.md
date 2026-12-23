# 실제 기기 연결하기

집에 있는 Matter 기기를 Alfredo에 등록하는 방법. Wi-Fi 전구 `WiZ A.E26`의 등록과 조작을 확인한 방법이며, 다른 제품, Thread 기기, 브리지 뒤의 기기는 미확인.

## 준비

- 기기와 같은 네트워크에 있는 컴퓨터. 확인한 환경은 macOS. 컨트롤러가 지원하는 운영체제는 64비트 Linux와 macOS 14 이상([운영체제 조건][os])
- [Go](https://go.dev/dl/) 1.27.5 이상과 [Node.js](https://nodejs.org/) 22.13 이상
- 제조사 앱이나 다른 스마트홈 앱으로 이미 집 네트워크에 연결한 기기. Alfredo에서 블루투스로 새 기기를 직접 등록하는 기능은 없음

`compose.yml`은 가상 기기 전용. Docker의 브리지 네트워크에서는 집 안의 기기가 보이지 않으므로 컨트롤러를 컴퓨터에서 직접 실행.

## 실행

> [!WARNING]
> `--listen-address`를 빼거나 IP 주소로 바꾸는 것은 금지. 컨트롤러 API에 인증이 없고, 기본값은 모든 네트워크에 공개. `127.0.0.1`로 열어도 그 컴퓨터의 브라우저에서 연 웹 페이지가 붙어 기기를 조작할 수 있음. 유닉스 소켓에는 브라우저 접속 불가.

1. 저장소 폴더에서 컨트롤러 실행. `en0`은 집 네트워크에 연결된 인터페이스 이름으로 변경. 이름을 확인하는 명령은 macOS `route get default`, Linux `ip route`

   ```bash
   mkdir -p -m 700 ~/.alfredo
   npx --yes matter-server@1.6.2 \
     --listen-address ~/.alfredo/matter.sock \
     --storage-path ~/.alfredo/matter \
     --primary-interface en0
   ```

2. 다른 터미널에서 Alfredo 실행. 첫 줄을 실행한 뒤 비밀번호를 입력하고 Enter. 이렇게 하면 명령 기록에 비밀번호가 남지 않음

   ```bash
   read -rs ALFREDO_PASSWORD && export ALFREDO_PASSWORD
   ALFREDO_MATTER_URL=unix://$HOME/.alfredo/matter.sock go run ./cmd/alfredo
   ```

3. <http://127.0.0.1:8090>에서 로그인. 휴대폰에서 접속하려면 2번의 둘째 줄 앞에 `ALFREDO_ADDR=0.0.0.0:8090` 추가

`~/.alfredo/matter`에는 기기를 조작하는 키가 있으므로 공유 금지. 지우면 모든 기기 다시 등록 필요.

## 페어링 코드 얻기

이미 다른 앱에 등록한 기기는 제품에 인쇄된 코드로 등록 불가. 그 앱에서 새 코드를 만들어 바로 **기기 추가**에 입력. 코드의 유효 시간은 최대 15분([Matter SDK][window]).

| 등록한 앱 | 새 코드를 만드는 곳 |
|---|---|
| WiZ | **Settings** → **Integrations** → **Matter** → 전구 선택 → 코드를 복사하고 **Start setup** ([영어 안내][wiz]) |
| iPhone 홈 | 기기 설정의 **페어링 모드 켜기** ([영어 화면 설명][home]) |
| Google Home | 기기 설정의 **Linked Matter apps & services** → **Link apps & services** → 앱 선택 → **Use pairing code** ([Google 도움말][google]) |

메뉴 이름은 링크한 문서 기준. 앱 버전에 따라 다를 수 있음.

등록이 끝나면 목록에서 기기의 이름 변경. 외부 도구가 기기를 부를 때 쓰는 이름.

## 여러 앱에서 함께 쓰기

Matter 기기는 여러 앱에 동시에 등록 가능. Alfredo에 등록해도 원래 앱의 등록은 유지. 다른 앱에서 기기를 켜고 끄면 Alfredo의 화면에도 반영.

Alfredo에서 기기를 삭제하면 Alfredo의 등록만 삭제. 꺼진 기기를 삭제하면 기기 쪽에 등록 정보가 남으므로 기기가 켜져 있을 때 삭제.

## 네트워크 조건

출처가 따로 없는 항목은 컨트롤러의 [운영체제 조건][os] 문서 기준.

- **같은 네트워크**: Matter가 기기를 찾는 방식은 다른 LAN이나 VLAN으로 넘어가지 않음. 컴퓨터, 기기, 휴대폰 모두 같은 네트워크에 연결. 손님용 Wi-Fi에는 기기 연결 금지
- **IPv6**: 컴퓨터의 네트워크 인터페이스에 IPv6 필요. 인터넷 회선의 IPv6는 불필요
- **공유기의 멀티캐스트 기능**: "멀티캐스트 최적화" 같은 필터와 mDNS 전달 기능 끄기
- **방화벽**: Matter 통신은 UDP를 쓰고 포트가 정해져 있지 않아 5540 포트만 여는 규칙으로는 부족. 기기를 찾는 데는 UDP 5353 사용
- **Thread 기기**: 같은 네트워크에 Thread Border Router 필요. Linux에서는 IPv6 경로 설정도 필요. Alfredo로는 미확인

## 안 될 때

| 보이는 것 | 확인할 것 |
|---|---|
| "Matter 컨트롤러가 연결되어 있지 않습니다" | 컨트롤러가 실행 중인지, `ALFREDO_MATTER_URL`의 소켓 경로가 같은지 확인 |
| "기기를 찾지 못했습니다" | 코드를 새로 만들어 바로 입력. 그래도 같으면 위의 네트워크 조건과 `--primary-interface`의 이름 확인 |
| "코드가 이 기기의 것이 아닙니다" | 인쇄된 코드가 아니라 앱에서 새로 만든 코드인지 확인 |
| "Matter 인증서를 확인하지 못해 등록하지 않았습니다" | 정식 인증을 받은 제품인지 확인 |
| "연결 끊김" | 기기의 전원 확인. 벽 스위치로 끈 전구는 조작 불가 |

- **VPN**: 컴퓨터의 VPN이 집 네트워크로 가는 경로를 바꿀 수 있으므로 VPN을 끄고 재시도
- **macOS의 로컬 네트워크 권한**: 터미널 앱에서 실행한 명령에는 자동으로 허용([Apple TN3179][tn3179]). 편집기 안의 터미널처럼 다른 앱에서 실행했다면 **시스템 설정 → 개인정보 보호 및 보안 → 로컬 네트워크**에서 그 앱 허용 필요

[os]: https://github.com/matter-js/matterjs-server/blob/main/docs/os_requirements.md
[window]: https://github.com/project-chip/connectedhomeip/blob/master/src/app/server/CommissioningWindowManager.cpp
[wiz]: https://robotpoweredhome.com/philips-wiz-homekit/
[home]: https://github.com/automatous-io/shelly-1-gen4-matter-thread/blob/main/docs/COMMISSIONING.md
[google]: https://support.google.com/googlehome/answer/13127223?hl=en
[tn3179]: https://developer.apple.com/documentation/technotes/tn3179-understanding-local-network-privacy
