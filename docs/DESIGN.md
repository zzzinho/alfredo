# Alfredo 설계

집 안의 Matter 기기를 한 서버에 연결하고, 웹 UI와 iPhone 단축어로 조작한다. 사용자는 한 명이다. 지금은 PoC다.

## 구조

```
iPhone 단축어 ── POST + Bearer 토큰 ─┐
                                     ├─▶ Alfredo (Go 바이너리 하나) ── WebSocket ─▶ matterjs-server ── Matter ─▶ 기기
웹 브라우저 ─── REST + SSE + 세션 ───┘
```

| 패키지 | 책임 |
|---|---|
| `internal/home` | 기기 모델. Matter attribute를 기기로, 조작을 cluster 명령으로 바꾼다 |
| `internal/matterjs` | 컨트롤러와의 WebSocket 연결, 재접속, 오류 변환 |
| `internal/httpapi` | REST, SSE, 로그인, 단축어 토큰 |
| `web` | 바이너리에 넣는 정적 웹 UI. 빌드 단계 없음 |
| `shortcut` | iPhone 단축어 원본. Mac에서 서명해 `web/static`에 넣는다 |

HTTP 계약은 [API.md](API.md)에 있다. 조사 근거는 [research](research)에 있다.

## 결정

### 1. Matter 처리는 matterjs-server에 맡긴다

Go 프로그램이 Matter 컨트롤러가 되는 방법 가운데 셋이 실제로 동작했다([조사](research/01-matter-controller.md)).

| 선택지 | 좋은 점 | 고르지 않은 이유 |
|---|---|---|
| **matterjs-server를 옆에 띄운다 (선택)** | CSA 인증, 기여자 30명 이상, 기기 재부팅 뒤에도 상태가 맞음 | Node 컨테이너 하나를 더 운영한다. 메모리 약 160~200MiB |
| `go-fabric`을 넣는다 | 프로세스 하나, 메모리 36MB | 2026-09에 시작한 사실상 1인 v0. 기기 재부팅 뒤 약 100초 동안 틀린 상태를 준다 |
| `chip-tool`을 부린다 | CHIP SDK 그대로 | 예제 앱이고 avahi와 dbus가 필요하다 |

집을 다루는 도구가 상태를 틀리게 말하면 쓸모가 없다. 그래서 프로세스 하나를 더 두는 비용을 택했다.

`go-fabric-server`가 같은 WebSocket API를 쓴다. 순수 Go로 가고 싶어지면 컨트롤러 주소를 바꾸는 것부터 시도한다.

### 2. 기기는 Matter endpoint 하나다

제품 하나가 센서 셋을 가지면 기기도 셋이다. 브리지 뒤의 기기도 같은 규칙으로 하나씩 보인다.
할 수 있는 일은 기기 종류가 아니라 cluster로 정한다. 처음 보는 종류여도 OnOff cluster가 있으면 켜고 끌 수 있다.

### 3. 꺼진 기기에는 명령을 보내지 않는다

컨트롤러는 꺼진 기기에 보낸 명령을 최대 약 90초 들고 있다가 기기가 돌아오면 실행한다([실측](research/02-matterjs-server.md)).
나간 뒤에 조명이 켜지는 일을 막으려고, 오프라인 기기에는 보내지 않고 바로 실패한다.
기기가 꺼진 직후 최대 약 2분은 오프라인인지 알 수 없다. 이때는 제한 시간 뒤에 "늦게 실행될 수 있다"고 알린다.

### 4. 단축어는 HTTP로 직접 부른다

서명된 단축어 파일을 웹 UI에서 내려받아 설치한다. 서버 주소와 토큰은 설치할 때 묻는다([조사](research/03-ios-shortcuts.md)).

- HomeKit 브리지는 뺐다. Go 라이브러리 `brutella/hap`이 2024-10 이후 멈췄고 한글 이름 페어링 문제가 열려 있다.
- iOS 앱은 뺐다. 유지 비용이 크고, 어차피 같은 HTTP API가 먼저 필요하다.

### 5. 도어락은 상태만 보여 준다

잘못 열린 문은 되돌릴 수 없다. 확인 단계, 기록, PIN 처리를 갖춘 뒤에 넣는다.

### 6. 보안은 비밀번호 하나와 단축어 토큰이다

- 비밀번호가 없으면 서버가 뜨지 않는다. 모든 API가 인증을 요구하므로 DNS rebinding용 `Host` 허용 목록은 두지 않는다.
- 단축어 토큰은 조회와 조작만 된다. 기기 등록과 삭제, 토큰 관리는 웹 로그인이 필요하다.
- matterjs-server에는 인증이 없다. 루프백에만 연다.

## 실제 기기로 가려면

컨트롤러는 기기와 같은 네트워크에 직접 붙어야 한다. macOS Docker 안에서는 실제 기기가 보이지 않는다([조사](research/04-real-devices-and-deploy.md)).

1. **시험**: Mac에서 `npx matter-server`를 직접 실행한다.
2. **상시 운영**: 쿠버네티스에 `hostNetwork` 파드로 올린다.

## 아직 하지 않는 것

도어락 조작, 방·장면·자동화, 블루투스로 새 기기 직접 등록, Thread 설정, 여러 사용자, 카메라 QR 스캔.
