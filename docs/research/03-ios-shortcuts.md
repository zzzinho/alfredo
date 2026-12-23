# iPhone 단축어에서 서버를 부르는 방법

조사일은 2026-12-23. 질문은 하나. iPhone의 단축어 앱에서 이 서버를 부르는 방법에는 무엇이 있고, 각각 실제로 어디까지 되는가.

표시는 네 가지

- **실측**: 시험한 Mac(macOS 27.2.1)이나 iOS 26.5 시뮬레이터에서 직접 해 본 결과
- **문서**: Apple, 라이브러리, 도구의 원문이나 소스에서 읽은 내용
- **2차**: 검색 결과 요약이나 제조사 안내, 포럼 글. 원문을 끝까지 확인하지 않음
- **추론**: 위 내용을 합친 판단. 실행해 보지 않음

현재 공개 버전은 iOS 27.3(2차 [1]). 시험한 Mac에 iOS 27 시뮬레이터가 없어 26.5로 실측. 실제 iPhone으로는 아무것도 확인하지 않음.

주소와 토큰을 따로 묻는 설치 방식은 조사 당시의 시험용 단축어 기준. 지금의 설치 방법은 [iPhone 단축어](../shortcuts.md) 참고.

## 요약

- 단축어에서 REST API를 직접 부르는 방법은 시뮬레이터에서 끝까지 동작. 평문 HTTP, `.local` 이름, Bearer 헤더, 한글이 든 JSON 본문 모두 가능
- Mac에서 서명한 `.shortcut` 파일을 서버가 내려주면 Safari로 설치 가능. 설치 중에 서버 주소와 토큰을 물어보게 할 수 있음(실측)
- 서명에는 macOS의 `shortcuts sign` 사용. Linux 서버만으로 "누구나 열 수 있는" 서명을 만드는 방법은 찾지 못함. 한 번 서명한 파일을 서버에 넣어 두면 서버는 서명할 필요가 없음
- 단축어는 HTTP 500을 오류로 보지 않음(실측). 그래서 응답 본문만으로 성공과 실패를 구분할 수 있어야 함
- HomeKit 브리지는 Go로 빌드와 기동까지 확인. `brutella/hap`은 2024-10 이후 commit이 없음. 페어링은 시험하지 않음

## 1. 비교

| 갈래 | 사용자 설치 단계 | 필요한 장비 | Siri | 집 밖 | 구현 비용 | 주요 한계 |
|---|---|---|---|---|---|---|
| A. URL 콘텐츠 가져오기를 손으로 작성 | 동작 4개 안팎을 직접 만들고, 첫 실행에서 허용 | iPhone | 단축어 이름을 말해서 실행(문서) | VPN 필요 | API만 | 단축어마다 손으로 제작 |
| B. 서명된 파일 배포 | 탭 8번, 입력 2번, 첫 실행 허용 1번(실측) | iPhone, 서명할 때만 Mac | A와 같음 | A와 같음 | API, 파일 하나, 안내 페이지 | 내용을 바꾸면 Mac에서 다시 서명 |
| B-2. iCloud 링크 배포 | 링크를 열고 추가(문서, 탭 수 미측정) | iPhone | A와 같음 | A와 같음 | API, 링크 하나 | 링크를 Apple 계정에서 손으로 생성 |
| C. HomeKit 브리지 | 홈 앱에서 코드 한 번 입력 | iPhone. 원격과 자동화에는 홈 허브 | 홈 앱의 기기 이름으로 바로 호출 | 홈 허브 필요 | HAP 서버와 기기 종류별 매핑 | 라이브러리가 멈춘 상태 |
| D. Matter 멀티 어드민 | 기기마다 코드를 만들어 공유 | iPhone, Matter 기기. Thread면 보더 라우터 | C와 같음 | 홈 허브 필요 | Apple 쪽 코드는 없음. 공유 창 열기만 구현 | Alfredo를 거치지 않음 |
| E. iOS 앱과 App Intents | 앱 설치. 무료 계정이면 7일마다 재설치 | iPhone, Mac과 Xcode | 앱이 정한 문구로 바로 호출(문서) | A와 같음 | 가장 큼. 앱을 따로 유지해야 함 | 서명 만료, 별도 코드베이스 |

A, B, E가 쓰는 HTTP API는 동일. C와 D는 그 API와 무관하게 추가 가능(추론).

## 2. 갈래 A: URL 콘텐츠 가져오기

### 실측

iOS 26.5 시뮬레이터에서 단축어를 실행하고 로컬 Go 서버의 기록으로 확인한 결과

| 항목 | 결과 |
|---|---|
| 평문 HTTP | 가능. 앱의 `Info.plist`에 `NSAllowsArbitraryLoads`가 켜져 있음(iOS 26.5, macOS 27.2.1 모두) |
| `.local` 이름 | 가능. `http://<Mac 이름>.local:35080`으로 보낸 요청 도착 |
| Bearer 헤더 | 가능. `Authorization: Bearer ...`가 그대로 도착 |
| JSON 본문 | 가능. `Content-Type: application/json`이 붙고 한글 값도 UTF-8로 도착 |
| 첫 연결 | 단축어와 호스트마다 허용 여부를 물음. 허용한 뒤 두 번째 실행에서는 묻지 않음 |
| HTTP 500 | 오류가 아님. 다음 동작이 계속 실행되고 본문도 전달 |
| 204 빈 응답 | 오류가 아님. 빈 값 전달 |
| `text/plain` 한글 응답 | 텍스트로 그대로 사용 가능 |
| 응답 없음 | 60초 뒤 "The request timed out."으로 중단 |
| 연결 거부 | "Could not connect to the server."로 중단 |
| 신뢰하지 않는 인증서 | "The certificate for this server is invalid."로 중단. 무시하고 진행하는 버튼 없음 |
| 직접 만든 CA를 신뢰시킨 뒤 | 같은 HTTPS 요청 성공 |
| 목록에서 고르기 | 가능. GET으로 목록을 받고, 키로 배열을 꺼내고, 고른 이름을 POST로 전송 |

첫 연결의 허용 창은 "example이 이 호스트에 연결하도록 허용"이라는 뜻. 호스트가 다르면 다시 묻는지는 직접 비교하지 않음. 따라서 한 단축어는 호스트를 하나만 쓰는 편이 안전(추론).

단축어가 값을 남기고 끝나면 "출력 허용" 창이 하나 더 나타남. `shortcuts://run-shortcut` 주소로 실행했을 때의 결과이며, 홈 화면이나 Siri에서도 뜨는지는 확인하지 못함.

### 문서

- 메서드는 GET, POST, PUT, PATCH, DELETE. 본문은 JSON, 양식, 파일 [2]
- OAuth 2는 지원하지 않음 [3]. 고정 토큰이 적합
- 앱이 로컬 네트워크에 접근하면 iOS가 허용 창을 표시. `.local` 이름 조회와 로컬 주소로 가는 TCP 연결이 모두 대상 [4]
- 시뮬레이터는 이 로컬 네트워크 허용을 흉내 내지 않음 [4]. **위 실측에서 창이 안 뜬 것은 근거가 되지 않음**
- 앱이 백그라운드에 있고 아직 허용받지 않았으면 iOS는 창 없이 접근을 차단 [4]. 단축어 앱에도 적용된다면, 자동화를 걸기 전에 앱을 열어 한 번 실행해야 함(추론)
- VPN 인터페이스는 로컬 네트워크로 치지 않음 [4]

## 3. 갈래 B: 서명된 단축어 파일

### 서명 실측

`shortcuts sign`의 모드는 두 가지

| 모드 | 여는 사람 | 담기는 정보 | 이번 조사 |
|---|---|---|---|
| `anyone` | 누구나 | Apple이 검증용 사본을 받음 [5] | 실행함 |
| `people-who-know-me` (기본값) | 나를 연락처에 가진 사람 | 내 연락처 정보가 파일에 포함 [5] | 실행하지 않음 |

- XML plist와 바이너리 plist 모두 종료 코드 0으로 서명 성공. 7KB 파일이 22KB로 증가
- 형식이 틀린 파일은 "The data couldn't be read because it isn't in the correct format."과 종료 코드 1로 종료
- 결과는 `AEA1` 컨테이너. 안의 인증서는 Apple Root CA - G3까지 이어짐. 잎 인증서는 서명 직전에 발급된 것이고 2028-01-19에 만료
- 서명을 풀어 원본과 비교한 결과 가져오기 질문과 동작은 그대로. Apple 도구가 바꾼 것은 버전 값과 빈 키 하나
- 한 바이트를 바꾸면 인증 실패. 서버가 서명된 파일에 토큰을 끼워 넣을 수 없다는 뜻

### 설치 실측

iOS 26.5 시뮬레이터의 Safari에서 `http://` 페이지의 링크로 설치한 순서

1. 링크를 누르고 "다운로드" 선택
2. 주소 막대의 페이지 메뉴에서 "다운로드" 열기
3. 파일을 누르면 단축어 앱 열림. **파일 이름이 단축어 이름으로 사용됨**
4. "단축어 설정" 선택
5. 서버 주소를 고치고 "다음" 선택
6. 토큰을 넣고 "단축어 추가" 선택
7. 첫 실행에서 연결 허용

되지 않은 것

- 서명되지 않은 파일은 열리지 않음. 표시된 문구는 "서명되지 않은 단축어 파일을 가져오는 동작은 지원되지 않습니다."
- `shortcuts://import-shortcut?url=...`에 서버의 파일 주소를 주면 실패. 표시된 문구는 "제공된 단축어 URL이 유효하지 않습니다." 탭 수를 줄이는 지름길로 쓸 수 없음

### Linux에서 서명

- `libshortcutsign`은 Linux에서 동작하지만 문서에 있는 것은 연락처 서명뿐. Apple 계정의 검증 인증서와 키를 기기에서 뽑아 와야 함 [6]. 최근 push는 2026-12-16
- `shortcut-signing-server`는 HTTP 서명 서버. macOS가 아닌 기계에서는 macOS 가상 머신을 쓰라고 안내 [7]. 최근 push는 2023-10
- 이 서버에는 필요 없음(추론). 주소와 토큰을 가져오기 질문으로 받으면 모두에게 같은 파일을 줄 수 있음. Mac에서 한 번 서명해 Go 바이너리에 넣으면 충분

### 가져오기 질문

원본은 [fixtures/shortcut-example.plist](fixtures/shortcut-example.plist). 서명, 설치, 질문 입력, POST 요청, 결과 표시까지 iOS 26.5 시뮬레이터에서 확인한 파일. 아래는 다시 확인하는 명령이며, 실행하면 파일이 Apple로 전송됨.

```bash
cp docs/research/fixtures/shortcut-example.plist /tmp/example.shortcut
shortcuts sign --mode anyone --input /tmp/example.shortcut --output /tmp/example.signed.shortcut
```

`WFWorkflowImportQuestions`의 각 항목은 `ActionIndex`와 `ParameterKey`로 답이 들어갈 곳을 지정. 이 파일은 텍스트 동작 두 개에 주소와 토큰을 받고, 나머지 동작이 그 값을 참조하는 구조.

## 4. 갈래 C: HomeKit 브리지

### 실측

`brutella/hap` v0.0.35로 브리지와 전구 하나를 만들어 시험한 결과

- Go 1.27.5로 빌드 가능. `CGO_ENABLED=0`인 linux/amd64 정적 바이너리도 생성
- 기동하면 `_hap._tcp`로 광고. `dns-sd`로 확인
- 페어링하지 않은 요청에는 400과 상태 `-70401`로 응답
- 이름을 "테스트 브리지"로 해도 기동과 광고 가능. 공백은 밑줄로 바뀜
- iPhone과의 페어링은 시험하지 않음

### 유지보수

- 마지막 commit은 2024-10-22. 보관 처리되지는 않음. 열린 이슈와 PR은 20건
- #9(미해결)는 이름이 ASCII가 아니면 페어링이 멈춘다는 보고. #54도 중국어 이름의 연결 문제. **한글 기기 이름에 같은 문제가 있는지 실물 확인 필요**
- #67은 iOS의 `ListPairings` 요청이 항상 400으로 실패한다는 보고와 수정안. 병합되지 않음
- #58은 브리지 뒤 기기의 상태가 홈 앱과 어긋난다는 보고
- 대안으로 Home Assistant는 Python 라이브러리 `HAP-python` 6.0.1을 사용 [8]. 조사한 Go 라이브러리 중 `brutella/hap`보다 널리 쓰이는 것은 찾지 못함

### 홈 허브

| 기능 | 홈 허브 |
|---|---|
| 같은 Wi-Fi에서 홈 앱과 Siri로 조작 | 필요 없음(추론. 페어링된 iPhone이 HAP으로 직접 통신) |
| 집 밖 조작 | 필요(문서 [9]) |
| 홈 앱의 자동화 | 필요(문서 [9]) |
| 다른 사람과 집 공유, 홈 알림 | 필요(문서 [10]) |

허브가 되는 것은 HomePod과 Apple TV. iPad는 최신 홈 구조에서 허브로 쓸 수 없음 [10].

브리지로 내보낸 기기는 단축어의 홈 제어 동작에도 나타날 것으로 예상(추론). 확인하지 않음.

## 5. 갈래 D: Matter 멀티 어드민

- Matter 기기는 여러 컨트롤러에 동시에 등록 가능. 홈 앱에서는 기기 상세 화면의 "페어링 모드 켜기"로 새 코드 생성(2차 [11]). 반대로 Alfredo에 먼저 붙였다면 Alfredo가 등록 창을 열고 코드를 보여 줘야 함(추론)
- Apple 문서끼리 어긋남. 한 문서는 iOS 18부터 홈 허브 없이 Matter 기기를 추가하고 조작할 수 있다고 설명 [12]. 다른 문서는 추가하려면 홈 허브가 있어야 한다고 설명 [9]. 허브 없이 쓸 계획이면 실물 확인 필요
- Thread 기기에는 Thread 보더 라우터가 필요. 예외로 iPhone 15 Pro 이후 기종은 허브 없이 조작 가능 [12]
- Apple Home에서 누른 조작은 Alfredo를 지나지 않음. Alfredo가 변화를 아는 방법은 상태 구독뿐(추론)
- Matter가 아닌 기기, 여러 기기를 묶은 장면, Alfredo의 자동화는 이 방법으로 iPhone에 나타나지 않음(추론)

Alfredo를 Matter 브리지로 만들어 Apple Home에 등록하는 변형도 있음. Homey가 이 방식이고, 인증받지 않은 기기 경고에서 "그래도 추가"를 눌러야 함(2차 [13]). Go로 Matter 기기 쪽을 구현할 수 있는지는 이 문서에서 다루지 않음.

## 6. 갈래 E: iOS 앱과 App Intents

- 앱이 제공하는 App Shortcuts는 설치 직후 설정 없이 Siri, Spotlight, 단축어 앱에 표시(2차 [14]). 기기 이름을 매개변수로 주면 단축어 편집기에서 고를 수 있음(추론)
- 무료 계정의 앱은 7일 뒤 만료되어 다시 빌드해 설치해야 함 [15]. 오래 쓰려면 유료 멤버십 필요
- 앱에는 로컬 네트워크 허용 문구가 필요하고, 첫 요청은 앱이 화면에 있을 때 보내야 함 [4]
- 앱도 HTTP API를 부르므로 A의 API가 먼저 있어야 함

## 7. 실행하는 곳

A, B로 만든 단축어에 해당

| 곳 | 되는가 | 근거 |
|---|---|---|
| Siri | 단축어 이름을 말하면 실행. HomePod과 Apple Watch에서도 가능 | 문서 [16] |
| 제어 센터 | 단축어를 컨트롤로 추가 | 2차 [17] |
| 동작 버튼 | iPhone 15 Pro 이후, 설정에서 단축어 선택 | 2차 [18] |
| 홈 화면 아이콘, 위젯 | 가능 | 문서(안내서 목차) |
| Apple Watch | "Apple Watch에서 보기"를 켜야 함 | 문서 [19] |
| NFC 태그 | 개인용 자동화로 실행 | 문서 [20] |

HomePod이 시킨 단축어의 요청이 어느 기기에서 나가는지는 확인하지 못함. 로컬 주소에 닿는지가 여기에 달려 있음.

### 자동화

- iOS 27 안내서가 확인 없이 실행할 수 있다고 꼽은 자동화는 시간, 도착, 떠남, Wi-Fi, NFC, 앱 등 [20]
- iOS 26.5 시뮬레이터의 시간, 도착, 떠남 화면에는 "확인 후 실행"과 "즉시 실행"이 모두 있음(실측). 기본은 "확인 후 실행"
- 도착과 떠남은 위치 서비스의 "알림 및 단축어 자동화"를 켜야 동작(실측, 화면 문구)
- iOS 27에서는 설정 위치가 바뀜. 단축어의 개인정보 보호에서 "잠겨 있을 때 실행 허용"을 켜는 방식 [20]. 자동화가 단축어 안에 들어가고 공유된 단축어에도 포함 [1]
- 떠남 자동화는 집 Wi-Fi가 끊긴 뒤 실행될 수 있음. 그때는 VPN 없이는 서버에 닿지 않음(추론)

## 8. 집 밖 접속

- Tailscale iOS 앱은 VPN On Demand를 지원. 집 Wi-Fi를 벗어나거나 `*.ts.net` 이름을 찾을 때 자동으로 연결. 단축어용 Connect 동작도 있음(2차 [21])
- On Demand를 켤 수 있는 VPN 앱은 한 번에 하나(2차 [21])
- `tailscale cert`는 `ts.net` 이름에 Let's Encrypt 인증서를 발급. 기기 이름이 공개 기록에 남음. 유효 기간은 90일이고, 파일로 받으면 직접 갱신해야 함 [22]
- 집 안팎에서 같은 주소를 쓰면 단축어는 하나로 충분. 후보는 Tailscale 이름이나 집 도메인. `.local` 이름은 집 안에서만 가능(추론)

## 9. 토큰 노출

- 토큰은 단축어 안에 평문으로 저장. 편집 화면을 열면 보임(실측)
- 단축어를 공유하면 텍스트 동작에 든 토큰이 함께 나갈 수 있음. 가져오기 질문이 걸린 칸은 공유할 때 비워진다는 설명이 있음 [23]. iCloud 동기화 경로에도 남음(추론)
- 평문 HTTP에서는 같은 네트워크의 기기가 토큰을 읽을 수 있음(추론). Tailscale을 거치면 구간 암호화
- 토큰을 URL에 넣으면 서버 접근 기록과 리버스 프록시 기록에 남음(추론). 그래서 헤더로 받아야 함
- 대응은 단축어 전용 토큰. 기기 조작만 허용하고, 기기별로 발급하고, 웹 UI에서 하나씩 폐기. 커미셔닝과 설정 변경 권한은 제외

## 10. API에 필요한 조건

1. **한 번의 요청으로 완료.** 기기 이름과 동작을 받아 바로 실행. 먼저 ID를 찾게 하지 않아야 함
2. **이름으로 호출.** 한글과 공백이 든 이름을 JSON 본문으로 받기. 이름이 겹치면 후보를 담아 거절. 이름을 바꿔도 단축어가 깨지지 않게 하려면 고정 ID나 별칭도 받아야 함
3. **조작은 POST로 받기.** 단축어에서 POST는 GET만큼 쉬움(실측). GET으로 상태를 바꾸면 링크 미리보기나 미리 불러오기가 기기를 움직일 수 있음(추론). GET은 조회에만 사용
4. **본문만으로 결과 구분.** 단축어는 상태 코드를 다음 동작에 넘기지 않음. 그래서 모든 응답에 사람이 읽을 문장이 필요. 예: `{"ok":true,"message":"거실 조명을 켰습니다","state":"on"}`
5. **짧은 평문 응답도 제공.** `Accept: text/plain`이나 별도 경로로 `거실 조명을 켰습니다`만 응답. 키를 꺼내는 동작이 하나 줄고 Siri가 읽기 좋음(추론). 204는 단축어에 빈 값으로 보이므로 피해야 함
6. **목록은 이름 배열로도 제공.** `{"devices":["거실 조명","fan"]}`은 "목록에서 선택"에 바로 사용 가능(실측). 객체 배열은 시험하지 않음
7. **60초보다 훨씬 먼저 응답.** 응답 없는 Matter 기기는 서버가 몇 초 안에 끊고 실패 문장을 줘야 함
8. **토큰은 `Authorization: Bearer`로 받기.** 로그인 화면이나 쿠키를 요구하지 않아야 함
9. **평문 HTTP에서도 동작.** HTTPS를 쓴다면 iPhone이 신뢰하는 인증서 필요
10. **서명된 파일 제공.** `application/octet-stream`과 `.shortcut` 확장자로 설치 성공. 파일 이름이 단축어 이름으로 사용됨. 설치 페이지에는 주소와 토큰 복사 버튼 필요
11. **`toggle` 말고 `on`과 `off`도 받기.** 자동화가 두 번 실행돼도 결과가 같음

## 11. 갈래마다 참이어야 하는 것

- **A가 맞으려면**: 단축어 수가 적고, 사용자가 직접 편집하는 편을 좋아해야 함. 집 밖에서도 쓰려면 VPN 필요
- **B가 맞으려면**: 같은 단축어를 여러 번 설치하거나 iPhone이 여러 대여야 함. 내용이 바뀔 때 Mac에서 다시 서명해도 괜찮아야 함. iOS 27.3에서도 26.5와 같은 순서로 설치되는 것도 조건
- **C가 맞으려면**: 기기 이름으로 Siri를 바로 부르고 홈 앱을 쓰는 것이 중요해야 함. `brutella/hap`이 iOS 27과 한글 이름으로 페어링되는 것도 조건. 라이브러리를 직접 고칠 각오 필요. 집 밖까지 원하면 홈 허브 필요
- **D가 맞으려면**: 기기가 모두 Matter이고 멀티 어드민을 지원해야 함. Alfredo를 거치지 않는 조작도 받아들일 수 있어야 함
- **E가 맞으려면**: 앱을 계속 유지할 뜻이 있어야 함. 유료 멤버십을 쓰거나 7일마다 다시 설치해야 함

## 12. 미확인 항목

실제 iPhone이 필요한 항목

- iOS 27.3에서 파일 설치와 가져오기 질문이 26.5와 같은지
- 단축어 앱의 로컬 네트워크 허용 창이 언제 뜨는지, 잠긴 상태의 자동화가 첫 실행에서 막히는지
- Siri, HomePod, Apple Watch에서 실행할 때 로컬 서버에 닿는지, 결과 문장을 읽는지
- 잠금 화면에서 실행할 때 잠금 해제를 요구하는지
- 홈 화면이나 Siri로 실행할 때도 "출력 허용" 창이 뜨는지
- 떠남 자동화와 VPN On Demand의 순서
- `brutella/hap` 페어링, 한글 이름, 단축어의 홈 제어 동작
- 홈 허브 없이 Matter 기기를 홈 앱에 추가할 수 있는지

그 밖에 확인하지 못한 항목

- 서명 인증서가 만료된 뒤(2028-01) 이미 만든 파일이 설치되는지
- 직접 만든 CA를 실제 iPhone에 넣는 절차. 시뮬레이터에서는 명령으로 설치
- 단축어를 공유할 때 텍스트 동작의 토큰이 실제로 비워지는지

## 13. 실측 방법

- 격리된 시뮬레이터(iPhone 17, iOS 26.5)를 새로 만들어 사용. 사용자의 단축어 보관함과 계정은 건드리지 않음. 시뮬레이터와 서버는 끝난 뒤 삭제
- 화면 조작에는 `idb` 1.8.0 사용
- 서명하려고 Apple로 보낸 파일은 네 개. 담긴 값은 `example.local`, `127.0.0.1`, 예시 토큰 자리뿐
- 60초 제한은 한 번 측정. 서버가 요청을 받은 때부터 클라이언트가 끊은 때까지의 시간

## 출처

1. [New in Shortcuts for iOS 27](https://support.apple.com/en-us/149045), [9to5Mac, iOS 27.3의 단축어 변경](https://9to5mac.com/2026/12/14/ios-27-3-gives-shortcuts-app-these-new-and-improved-features/)
2. [Request your first API](https://support.apple.com/guide/shortcuts/request-your-first-api-apd58d46713f/ios)
3. [API limitations](https://support.apple.com/guide/shortcuts/api-limitations-apd891a6c84e/ios)
4. [TN3179: Understanding local network privacy](https://developer.apple.com/documentation/technotes/tn3179-understanding-local-network-privacy)
5. [Share shortcuts](https://support.apple.com/guide/shortcuts/share-shortcuts-apdf01f8c054/ios)
6. [0xilis/libshortcutsign](https://github.com/0xilis/libshortcutsign)
7. [scaxyz/shortcut-signing-server](https://github.com/scaxyz/shortcut-signing-server)
8. [brutella/hap](https://github.com/brutella/hap), 이슈 [#9](https://github.com/brutella/hap/issues/9), [#54](https://github.com/brutella/hap/issues/54), [#58](https://github.com/brutella/hap/issues/58), [#67](https://github.com/brutella/hap/issues/67), [Home Assistant HomeKit Bridge manifest](https://github.com/home-assistant/core/blob/dev/homeassistant/components/homekit/manifest.json)
9. [홈 허브 설정](https://support.apple.com/en-us/102557)
10. [Update Apple Home](https://support.apple.com/en-us/102287)
11. [Silicon Labs, multi-admin 안내](https://docs.silabs.com/matter/2.7.0/matter-ecosystems/multicontroller-ecosystem), [TP-Link FAQ 3573](https://www.tp-link.com/uk-ua/support/faq/3573/)
12. [Apple Home에서 Matter 기기 쓰기](https://support.apple.com/en-us/102135)
13. [Homey Matter Bridge 안내](https://support.homey.app/hc/en-us/articles/26204255659676-How-to-control-your-devices-in-Apple-Home-with-the-Matter-Bridge-app)
14. [Shortcuts for developers](https://developer.apple.com/shortcuts/)
15. [Compare memberships](https://developer.apple.com/support/compare-memberships/)
16. [Run shortcuts with Siri](https://support.apple.com/guide/shortcuts/run-shortcuts-with-siri-apd07c25bb38/ios)
17. [Run shortcuts from Control Center](https://support.apple.com/guide/shortcuts/run-shortcuts-from-control-center-apd06a9201d4/ios)
18. [Run shortcuts with the Action button](https://support.apple.com/guide/shortcuts/run-shortcuts-with-the-action-button-apdfea15680b/ios)
19. [Run shortcuts from Apple Watch](https://support.apple.com/guide/shortcuts/run-shortcuts-from-apple-watch-apd5888b0858/ios)
20. [Add automations](https://support.apple.com/guide/shortcuts/add-automations-apdfbdbd7123/ios)
21. [Tailscale VPN On Demand](https://tailscale.com/docs/features/client/ios-vpn-on-demand), [Tailscale 단축어](https://tailscale.com/docs/features/mac-ios-shortcuts)
22. [Tailscale HTTPS](https://tailscale.com/kb/1153/enabling-https)
23. [Add import questions](https://support.apple.com/guide/shortcuts/add-import-questions-to-shared-shortcuts-apdf330fd3a0/ios)
