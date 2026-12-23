# iPhone 단축어에서 서버를 부르는 방법

조사일은 2026-12-23이다. 질문은 하나다. iPhone의 단축어 앱에서 이 서버를 부르는 방법에는 무엇이 있고, 각각 실제로 어디까지 되는가.

표시는 네 가지다.

- **실측**: 이 Mac(macOS 27.2.1)이나 iOS 26.5 시뮬레이터에서 직접 해 본 결과
- **문서**: Apple, 라이브러리, 도구의 원문이나 소스에서 읽은 내용
- **2차**: 검색 결과 요약이나 제조사 안내, 포럼 글. 원문을 끝까지 확인하지 않았다
- **추론**: 위 내용을 합친 판단. 실행해 보지 않았다

현재 공개 버전은 iOS 27.3이다(2차 [1]). 이 Mac에는 iOS 27 시뮬레이터가 없어 26.5로 실측했다. 실제 iPhone으로는 아무것도 확인하지 않았다.

## 요약

- 단축어에서 REST API를 직접 부르는 방법은 시뮬레이터에서 끝까지 동작했다. 평문 HTTP, `.local` 이름, Bearer 헤더, 한글이 든 JSON 본문이 모두 된다.
- Mac에서 서명한 `.shortcut` 파일을 서버가 내려주면 Safari로 설치된다. 설치 중에 서버 주소와 토큰을 물어보게 할 수 있다(실측).
- 서명은 macOS의 `shortcuts sign`으로 했다. Linux 서버만으로 "누구나 열 수 있는" 서명을 만드는 방법은 찾지 못했다. 한 번 서명한 파일을 서버에 넣어 두면 서버는 서명할 필요가 없다.
- 단축어는 HTTP 500을 오류로 보지 않는다(실측). 응답 본문만으로 성공과 실패를 구분할 수 있어야 한다.
- HomeKit 브리지는 Go로 빌드하고 기동했다. `brutella/hap`은 2024-10 이후 commit이 없다. 페어링은 시험하지 않았다.

## 1. 비교

| 갈래 | 사용자 설치 단계 | 필요한 장비 | Siri | 집 밖 | 구현 비용 | 주요 한계 |
|---|---|---|---|---|---|---|
| A. URL 콘텐츠 가져오기를 손으로 작성 | 동작 4개 안팎을 직접 만들고, 첫 실행에서 허용 | iPhone | 단축어 이름을 말한다(문서) | VPN 필요 | API만 | 단축어마다 손으로 만든다 |
| B. 서명된 파일 배포 | 탭 8번, 입력 2번, 첫 실행 허용 1번(실측) | iPhone, 서명할 때만 Mac | A와 같다 | A와 같다 | API, 파일 하나, 안내 페이지 | 내용을 바꾸면 Mac에서 다시 서명한다 |
| B-2. iCloud 링크 배포 | 링크를 열고 추가(문서, 탭 수 미측정) | iPhone | A와 같다 | A와 같다 | API, 링크 하나 | 링크를 Apple 계정에서 손으로 만든다 |
| C. HomeKit 브리지 | 홈 앱에서 코드 한 번 입력 | iPhone. 원격과 자동화에는 홈 허브 | 홈 앱의 기기 이름으로 바로 부른다 | 홈 허브 필요 | HAP 서버와 기기 종류별 매핑 | 라이브러리가 멈춰 있다 |
| D. Matter 멀티 어드민 | 기기마다 코드를 만들어 공유 | iPhone, Matter 기기. Thread면 보더 라우터 | C와 같다 | 홈 허브 필요 | Apple 쪽 코드는 없다. 공유 창 열기만 구현 | Alfredo를 거치지 않는다 |
| E. iOS 앱과 App Intents | 앱 설치. 무료 계정이면 7일마다 재설치 | iPhone, Mac과 Xcode | 앱이 정한 문구로 바로 부른다(문서) | A와 같다 | 가장 크다. 앱을 따로 유지한다 | 서명 만료, 별도 코드베이스 |

A, B, E는 같은 HTTP API를 쓴다. C와 D는 그 API와 무관하게 더할 수 있다(추론).

## 2. 갈래 A: URL 콘텐츠 가져오기

### 실측

iOS 26.5 시뮬레이터에서 단축어를 실행하고 로컬 Go 서버의 기록을 읽었다.

| 항목 | 결과 |
|---|---|
| 평문 HTTP | 된다. 앱의 `Info.plist`에 `NSAllowsArbitraryLoads`가 켜져 있다(iOS 26.5, macOS 27.2.1 모두) |
| `.local` 이름 | 된다. `http://<Mac 이름>.local:35080`으로 요청이 왔다 |
| Bearer 헤더 | 된다. `Authorization: Bearer ...`가 그대로 왔다 |
| JSON 본문 | 된다. `Content-Type: application/json`이 붙고 한글 값도 UTF-8로 왔다 |
| 첫 연결 | 단축어와 호스트마다 허용을 묻는다. 허용한 뒤 두 번째 실행에서는 묻지 않았다 |
| HTTP 500 | 오류가 아니다. 다음 동작이 계속 실행되고 본문이 전달된다 |
| 204 빈 응답 | 오류가 아니다. 빈 값이 전달된다 |
| `text/plain` 한글 응답 | 텍스트로 그대로 쓸 수 있다 |
| 응답 없음 | 60초 뒤 "The request timed out."으로 멈춘다 |
| 연결 거부 | "Could not connect to the server."로 멈춘다 |
| 신뢰하지 않는 인증서 | "The certificate for this server is invalid."로 멈춘다. 무시하고 진행하는 버튼이 없다 |
| 직접 만든 CA를 신뢰시킨 뒤 | 같은 HTTPS 요청이 성공한다 |
| 목록에서 고르기 | 된다. GET으로 목록을 받고, 키로 배열을 꺼내고, 고른 이름을 POST로 보냈다 |

첫 연결의 허용 창은 이런 뜻이다. "example이 이 호스트에 연결하도록 허용". 호스트가 다르면 다시 묻는지는 직접 비교하지 않았다. 따라서 한 단축어는 호스트를 하나만 쓰는 편이 안전하다(추론).

단축어가 값을 남기고 끝나면 "출력 허용" 창이 하나 더 떴다. `shortcuts://run-shortcut` 주소로 실행했을 때의 결과다. 홈 화면이나 Siri에서도 뜨는지는 모른다.

### 문서

- 메서드는 GET, POST, PUT, PATCH, DELETE다. 본문은 JSON, 양식, 파일이다 [2].
- OAuth 2는 지원하지 않는다 [3]. 고정 토큰이 맞다.
- 앱이 로컬 네트워크에 접근하면 iOS가 허용 창을 띄운다. `.local` 이름 조회와 로컬 주소로 가는 TCP 연결이 모두 대상이다 [4].
- 시뮬레이터는 이 로컬 네트워크 허용을 흉내 내지 않는다 [4]. **위 실측에서 창이 안 뜬 것은 근거가 되지 않는다.**
- 앱이 백그라운드에 있고 아직 허용받지 않았으면 iOS는 창 없이 접근을 막는다 [4]. 단축어 앱에도 적용된다면, 자동화를 걸기 전에 앱을 열어 한 번 실행해야 한다(추론).
- VPN 인터페이스는 로컬 네트워크로 치지 않는다 [4].

## 3. 갈래 B: 서명된 단축어 파일

### 서명 실측

`shortcuts sign`에는 두 모드가 있다.

| 모드 | 여는 사람 | 담기는 정보 | 이번 조사 |
|---|---|---|---|
| `anyone` | 누구나 | Apple이 검증용 사본을 받는다 [5] | 실행했다 |
| `people-who-know-me` (기본값) | 나를 연락처에 가진 사람 | 내 연락처 정보가 파일에 들어간다 [5] | 실행하지 않았다 |

- XML plist와 바이너리 plist가 모두 종료 코드 0으로 서명됐다. 7KB 파일이 22KB가 됐다.
- 형식이 틀린 파일은 "The data couldn't be read because it isn't in the correct format."과 종료 코드 1로 끝났다.
- 결과는 `AEA1` 컨테이너다. 안의 인증서는 Apple Root CA - G3까지 이어진다. 잎 인증서는 서명 직전에 발급됐고 2028-01-19에 만료된다.
- 서명을 풀어 원본과 비교했다. 가져오기 질문과 동작이 그대로였다. Apple 도구가 바꾼 것은 버전 값과 빈 키 하나다.
- 한 바이트를 바꾸면 인증에 실패했다. 서버가 서명된 파일에 토큰을 끼워 넣을 수 없다는 뜻이다.

### 설치 실측

iOS 26.5 시뮬레이터의 Safari에서 `http://` 페이지의 링크를 눌렀다.

1. 링크를 누르고 "다운로드"를 누른다.
2. 주소 막대의 페이지 메뉴에서 "다운로드"를 연다.
3. 파일을 누르면 단축어 앱이 열린다. **파일 이름이 단축어 이름이 된다.**
4. "단축어 설정"을 누른다.
5. 서버 주소를 고치고 "다음"을 누른다.
6. 토큰을 넣고 "단축어 추가"를 누른다.
7. 첫 실행에서 연결을 허용한다.

되지 않은 것도 있다.

- 서명되지 않은 파일은 열리지 않는다. "서명되지 않은 단축어 파일을 가져오는 동작은 지원되지 않습니다."
- `shortcuts://import-shortcut?url=...`에 서버의 파일 주소를 주면 실패한다. "제공된 단축어 URL이 유효하지 않습니다." 탭 수를 줄이는 지름길로 쓸 수 없다.

### Linux에서 서명

- `libshortcutsign`은 Linux에서 동작하지만 연락처 서명만 문서에 있다. Apple 계정의 검증 인증서와 키를 기기에서 뽑아 와야 한다 [6]. 최근 push는 2026-12-16이다.
- `shortcut-signing-server`는 HTTP 서명 서버다. macOS가 아닌 기계에서는 macOS 가상 머신을 쓰라고 안내한다 [7]. 최근 push는 2023-10이다.
- 이 서버에는 필요가 없다(추론). 주소와 토큰을 가져오기 질문으로 받으면 모두에게 같은 파일을 줄 수 있다. Mac에서 한 번 서명해 Go 바이너리에 넣으면 된다.

### 가져오기 질문

원본은 [fixtures/shortcut-example.plist](fixtures/shortcut-example.plist)에 있다. 서명, 설치, 질문 입력, POST 요청, 결과 표시까지 iOS 26.5 시뮬레이터에서 확인한 파일이다. 다시 확인하는 명령은 다음과 같다. 이 명령은 파일을 Apple로 보낸다.

```bash
cp docs/research/fixtures/shortcut-example.plist /tmp/example.shortcut
shortcuts sign --mode anyone --input /tmp/example.shortcut --output /tmp/example.signed.shortcut
```

`WFWorkflowImportQuestions`의 각 항목은 `ActionIndex`와 `ParameterKey`로 답이 들어갈 곳을 가리킨다. 이 파일은 텍스트 동작 두 개에 주소와 토큰을 받고, 나머지 동작이 그 값을 참조한다.

## 4. 갈래 C: HomeKit 브리지

### 실측

`brutella/hap` v0.0.35로 브리지와 전구 하나를 만들었다.

- Go 1.27.5로 빌드된다. `CGO_ENABLED=0`인 linux/amd64 정적 바이너리도 나온다.
- 기동하면 `_hap._tcp`로 광고된다. `dns-sd`로 보였다.
- 페어링하지 않은 요청에는 400과 상태 `-70401`을 준다.
- 이름을 "테스트 브리지"로 해도 기동과 광고는 된다. 공백은 밑줄로 바뀐다.
- iPhone과의 페어링은 시험하지 않았다.

### 유지보수

- 마지막 commit은 2024-10-22다. 보관 처리되지는 않았다. 열린 이슈와 PR은 20건이다.
- #9(미해결)는 이름이 ASCII가 아니면 페어링이 멈춘다고 한다. #54도 중국어 이름의 연결 문제다. **한글 기기 이름에 같은 문제가 있는지 실물로 확인해야 한다.**
- #67은 iOS의 `ListPairings` 요청이 항상 400으로 실패한다고 보고하고 수정안을 냈다. 병합되지 않았다.
- #58은 브리지 뒤 기기의 상태가 홈 앱과 어긋난다고 한다.
- 대안으로 Home Assistant는 Python 라이브러리 `HAP-python` 6.0.1을 쓴다 [8]. 조사한 Go 라이브러리 중 `brutella/hap`보다 널리 쓰이는 것은 찾지 못했다.

### 홈 허브

| 기능 | 홈 허브 |
|---|---|
| 같은 Wi-Fi에서 홈 앱과 Siri로 조작 | 필요 없다(추론. 페어링된 iPhone이 HAP으로 직접 통신한다) |
| 집 밖 조작 | 필요하다(문서 [9]) |
| 홈 앱의 자동화 | 필요하다(문서 [9]) |
| 다른 사람과 집 공유, 홈 알림 | 필요하다(문서 [10]) |

허브가 되는 것은 HomePod과 Apple TV다. iPad는 최신 홈 구조에서 허브가 되지 못한다 [10].

브리지로 내보낸 기기는 단축어의 홈 제어 동작에도 나타날 것이다(추론). 확인하지 않았다.

## 5. 갈래 D: Matter 멀티 어드민

- Matter 기기는 여러 컨트롤러에 동시에 등록할 수 있다. 홈 앱에서는 기기 상세 화면의 "페어링 모드 켜기"로 새 코드를 만든다(2차 [11]). 반대로 Alfredo에 먼저 붙였다면 Alfredo가 등록 창을 열고 코드를 보여 줘야 한다(추론).
- Apple 문서끼리 어긋난다. 한 문서는 iOS 18부터 홈 허브 없이 Matter 기기를 추가하고 조작할 수 있다고 한다 [12]. 다른 문서는 추가하려면 홈 허브가 있어야 한다고 한다 [9]. 허브 없이 쓸 계획이면 실물로 확인해야 한다.
- Thread 기기는 Thread 보더 라우터가 필요하다. 예외로 iPhone 15 Pro 이후 기종은 허브 없이 조작할 수 있다 [12].
- Apple Home에서 누른 조작은 Alfredo를 지나지 않는다. Alfredo는 상태 구독으로만 변화를 안다(추론).
- Matter가 아닌 기기, 여러 기기를 묶은 장면, Alfredo의 자동화는 이 방법으로 iPhone에 나타나지 않는다(추론).

Alfredo를 Matter 브리지로 만들어 Apple Home에 등록하는 변형도 있다. Homey가 이 방식이고, 인증받지 않은 기기 경고에서 "그래도 추가"를 누른다(2차 [13]). Go로 Matter 기기 쪽을 구현할 수 있는지는 이 조각에서 보지 않았다.

## 6. 갈래 E: iOS 앱과 App Intents

- 앱이 제공하는 App Shortcuts는 설치 직후 설정 없이 Siri, Spotlight, 단축어 앱에 나타난다(2차 [14]). 기기 이름을 매개변수로 주면 단축어 편집기에서 고를 수 있다(추론).
- 무료 계정의 앱은 7일 뒤 만료된다. 다시 빌드해 설치해야 한다 [15]. 오래 쓰려면 유료 멤버십이 필요하다.
- 앱에는 로컬 네트워크 허용 문구가 필요하고, 첫 요청은 앱이 화면에 있을 때 해야 한다 [4].
- 앱도 HTTP API를 부르므로 A의 API가 먼저 있어야 한다.

## 7. 실행하는 곳

A, B로 만든 단축어에 해당한다.

| 곳 | 되는가 | 근거 |
|---|---|---|
| Siri | 단축어 이름을 말하면 실행된다. HomePod과 Apple Watch에서도 된다 | 문서 [16] |
| 제어 센터 | 단축어를 컨트롤로 추가한다 | 2차 [17] |
| 동작 버튼 | iPhone 15 Pro 이후, 설정에서 단축어를 고른다 | 2차 [18] |
| 홈 화면 아이콘, 위젯 | 된다 | 문서(안내서 목차) |
| Apple Watch | "Apple Watch에서 보기"를 켜야 한다 | 문서 [19] |
| NFC 태그 | 개인용 자동화로 실행한다 | 문서 [20] |

HomePod이 시킨 단축어의 요청이 어느 기기에서 나가는지는 확인하지 못했다. 로컬 주소에 닿는지가 여기에 달려 있다.

### 자동화

- iOS 27 안내서는 확인 없이 실행할 수 있는 자동화로 시간, 도착, 떠남, Wi-Fi, NFC, 앱 등을 든다 [20].
- iOS 26.5 시뮬레이터의 시간, 도착, 떠남 화면에 "확인 후 실행"과 "즉시 실행"이 모두 있었다(실측). 기본은 "확인 후 실행"이었다.
- 도착과 떠남은 위치 서비스의 "알림 및 단축어 자동화"를 켜야 동작한다(실측, 화면 문구).
- iOS 27에서는 설정 위치가 바뀌었다. 단축어의 개인정보 보호에서 "잠겨 있을 때 실행 허용"을 켠다 [20]. 자동화가 단축어 안에 들어가고 공유된 단축어에도 담긴다 [1].
- 떠남 자동화는 집 Wi-Fi가 끊긴 뒤 실행될 수 있다. 그때는 VPN 없이는 서버에 닿지 않는다(추론).

## 8. 집 밖 접속

- Tailscale iOS 앱은 VPN On Demand를 지원한다. 집 Wi-Fi를 벗어나거나 `*.ts.net` 이름을 찾을 때 자동으로 연결한다. 단축어용 Connect 동작도 있다(2차 [21]).
- On Demand를 켠 VPN 앱은 한 번에 하나다(2차 [21]).
- `tailscale cert`는 `ts.net` 이름에 Let's Encrypt 인증서를 준다. 기기 이름이 공개 기록에 남는다. 유효 기간은 90일이고, 파일로 받으면 직접 갱신한다 [22].
- 집 안팎에서 같은 주소를 쓰면 단축어를 하나만 두면 된다. Tailscale 이름이나 집 도메인이 후보다. `.local` 이름은 집 안에서만 된다(추론).

## 9. 토큰 노출

- 토큰은 단축어 안에 평문으로 있다. 편집 화면을 열면 보인다(실측).
- 단축어를 공유하면 텍스트 동작에 든 토큰이 함께 나갈 수 있다. 가져오기 질문이 걸린 칸은 공유할 때 비워진다고 한다 [23]. iCloud 동기화 경로에도 남는다(추론).
- 평문 HTTP에서는 같은 네트워크의 기기가 토큰을 읽을 수 있다(추론). Tailscale을 거치면 구간이 암호화된다.
- 토큰을 URL에 넣으면 서버 접근 기록과 리버스 프록시 기록에 남는다(추론). 헤더로 받는다.
- 대응은 단축어 전용 토큰이다. 기기 조작만 허용하고, 기기별로 발급하고, 웹 UI에서 하나씩 폐기한다. 커미셔닝과 설정 변경 권한은 주지 않는다.

## 10. API에 필요한 조건

1. **한 번의 요청으로 끝난다.** 기기 이름과 동작을 받아 바로 실행한다. 먼저 ID를 찾게 하지 않는다.
2. **이름으로 부른다.** 한글과 공백이 든 이름을 JSON 본문으로 받는다. 이름이 겹치면 후보를 담아 거절한다. 이름을 바꿔도 단축어가 깨지지 않게 하려면 고정 ID나 별칭도 받는다.
3. **조작은 POST로 받는다.** 단축어에서 POST는 GET만큼 쉽다(실측). GET으로 상태를 바꾸면 링크 미리보기나 미리 불러오기가 기기를 움직일 수 있다(추론). GET은 조회에만 쓴다.
4. **본문만으로 결과를 안다.** 단축어는 상태 코드를 다음 동작에 넘기지 않았다. 모든 응답에 사람이 읽을 문장을 넣는다. 예: `{"ok":true,"message":"거실 조명을 켰습니다","state":"on"}`
5. **짧은 평문 응답도 준다.** `Accept: text/plain`이나 별도 경로로 `거실 조명을 켰습니다`만 준다. 키를 꺼내는 동작이 하나 줄고 Siri가 읽기 좋다(추론). 204는 단축어에 빈 값으로 보이므로 피한다.
6. **목록은 이름 배열로도 준다.** `{"devices":["거실 조명","fan"]}`은 "목록에서 선택"에 바로 들어갔다(실측). 객체 배열은 시험하지 않았다.
7. **60초보다 훨씬 먼저 답한다.** 응답 없는 Matter 기기는 서버가 몇 초 안에 끊고 실패 문장을 준다.
8. **토큰은 `Authorization: Bearer`로 받는다.** 로그인 화면이나 쿠키를 요구하지 않는다.
9. **평문 HTTP에서도 동작한다.** HTTPS를 쓴다면 iPhone이 신뢰하는 인증서를 쓴다.
10. **서명된 파일을 내려준다.** `application/octet-stream`과 `.shortcut` 확장자로 설치됐다. 파일 이름이 단축어 이름이 된다. 설치 페이지에는 주소와 토큰 복사 버튼을 둔다.
11. **`toggle` 말고 `on`과 `off`도 받는다.** 자동화가 두 번 실행돼도 결과가 같다.

## 11. 갈래마다 참이어야 하는 것

- **A가 맞으려면**: 단축어 수가 적고, 사용자가 직접 편집하는 편을 좋아한다. 집 밖에서도 쓰려면 VPN을 쓴다.
- **B가 맞으려면**: 같은 단축어를 여러 번 설치하거나 iPhone이 여러 대다. 내용이 바뀔 때 Mac에서 다시 서명해도 괜찮다. iOS 27.3에서도 26.5와 같은 순서로 설치된다.
- **C가 맞으려면**: 기기 이름으로 Siri를 바로 부르고 홈 앱을 쓰는 것이 중요하다. `brutella/hap`이 iOS 27과 한글 이름으로 페어링된다. 라이브러리를 직접 고칠 각오가 있다. 집 밖까지 원하면 홈 허브가 있다.
- **D가 맞으려면**: 기기가 모두 Matter이고 멀티 어드민을 지원한다. Alfredo를 거치지 않는 조작을 받아들인다.
- **E가 맞으려면**: 앱을 계속 유지할 뜻이 있다. 유료 멤버십을 쓰거나 7일마다 다시 설치한다.

## 12. 미확인 항목

실제 iPhone이 있어야 한다.

- iOS 27.3에서 파일 설치와 가져오기 질문이 26.5와 같은지
- 단축어 앱의 로컬 네트워크 허용 창이 언제 뜨는지, 잠긴 상태의 자동화가 첫 실행에서 막히는지
- Siri, HomePod, Apple Watch에서 실행할 때 로컬 서버에 닿는지, 결과 문장을 읽는지
- 잠금 화면에서 실행할 때 잠금 해제를 요구하는지
- 홈 화면이나 Siri로 실행할 때도 "출력 허용" 창이 뜨는지
- 떠남 자동화와 VPN On Demand의 순서
- `brutella/hap` 페어링, 한글 이름, 단축어의 홈 제어 동작
- 홈 허브 없이 Matter 기기를 홈 앱에 추가할 수 있는지

그 밖에 확인하지 못한 것도 있다.

- 서명 인증서가 만료된 뒤(2028-01) 이미 만든 파일이 설치되는지
- 직접 만든 CA를 실제 iPhone에 넣는 절차. 시뮬레이터에서는 명령으로 넣었다
- 단축어를 공유할 때 텍스트 동작의 토큰이 실제로 비워지는지

## 13. 실측 방법

- 격리된 시뮬레이터(iPhone 17, iOS 26.5)를 새로 만들어 썼다. 사용자의 단축어 보관함과 계정은 건드리지 않았다. 시뮬레이터와 서버는 끝난 뒤 지웠다.
- 화면 조작에는 `idb` 1.8.0을 썼다.
- 서명하려고 Apple로 보낸 파일은 네 개다. `example.local`, `127.0.0.1`, 예시 토큰 자리만 들어 있었다.
- 60초 제한은 한 번 쟀다. 서버가 요청을 받은 때부터 클라이언트가 끊은 때까지다.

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
