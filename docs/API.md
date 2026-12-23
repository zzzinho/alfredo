# HTTP API

웹 UI와 외부 도구가 쓰는 API. 외부 도구를 처음 연결한다면 [integrations.md](integrations.md) 먼저 참고. 기기 JSON의 모양은 `internal/home/home.go`의 `Device`가 기준.

## 공통 규칙

- 상태를 바꾸는 요청에는 GET 사용 불가
- 오류 응답은 항상 `{"ok": false, "message": "사람이 읽을 문장"}`이고 상태 코드도 일치
- `node_id`는 큰 정수라 문자열로 전달
- 조명의 `color`와 `color_temp`는 지금 빛나는 쪽 하나만 전달
- `net/http.CrossOriginProtection`을 모든 경로에 적용

| 오류 (`internal/home`) | 상태 코드 |
|---|---|
| `ErrInvalid` | 400 |
| 로그인 안 됨, 토큰 틀림 | 401 |
| `ErrNotFound` | 404 |
| `ErrNameTaken` | 409 |
| `ErrUnsupported` | 422 |
| `ErrRejected` | 502 |
| `ErrOffline`, `ErrControllerDown` | 503 |
| `ErrTimeout` | 504 |
| 다른 사이트에서 온 요청 | 403 |
| 받지 않는 메서드 | 405 |
| 본문이 64KB 초과 | 413 |
| 로그인 실패가 이어짐 | 429 + `Retry-After` |
| 그 밖의 오류 | 500 |

## 인증

| 대상 | 방법 | 닿는 경로 |
|---|---|---|
| 웹 UI | 비밀번호 하나로 로그인한 세션 쿠키 `alfredo_session` (`HttpOnly`, `SameSite=Lax`) | 아래 "웹 UI" 전체 |
| 외부 도구 | 연결 토큰 `Authorization: Bearer <토큰>` | `/api/integrations/*`만 |

연결 토큰은 32바이트 난수이고 서버에는 SHA-256 해시만 저장. 원문은 만들 때 한 번만 표시.
연결 토큰으로는 등록, 삭제, 이름 바꾸기, 토큰 관리 불가.

인증 없이 닿는 경로: `GET /healthz`, 정적 파일(`/`, `/app.js`, `/alfredo.shortcut` 등), `POST /api/login`.

## 웹 UI

| 메서드와 경로 | 요청 | 응답 |
|---|---|---|
| `POST /api/login` | `{"password"}` | 200 `{"ok":true}` + 쿠키 |
| `POST /api/logout` | 없음 | 200 `{"ok":true}` |
| `GET /api/devices` | 없음 | `Snapshot` |
| `GET /api/events` | 없음 | SSE. 아래 참고 |
| `POST /api/devices/{id}/command` | `Command` 예: `{"action":"set_brightness","value":40}` | 200 `{"ok":true}`. 새 상태는 SSE로 전달 |
| `PATCH /api/devices/{id}` | `{"name"}` | 200 `Device` |
| `DELETE /api/nodes/{node_id}` | 없음 | 200 `{"ok":true}`. 그 노드의 기기 모두 삭제 |
| `POST /api/commissions` | `{"code"}` (수동 코드 또는 `MT:` QR 문자열) | 202 `Commission`. 진행은 SSE로 전달 |
| `GET /api/tokens` | 없음 | `{"tokens":[{"id","name","created_at","last_used_at"}]}`. 쓴 적이 없으면 `last_used_at`은 `null` |
| `POST /api/tokens` | `{"name"}` | 201 `{"id","name","created_at","token"}` |
| `DELETE /api/tokens/{id}` | 없음 | 200 `{"ok":true}` |

### SSE

접속하면 전체 상태를 한 번 보내고, 그 뒤에는 변화만 전송. 다시 접속하면 처음부터 다시 시작.

| event | data |
|---|---|
| `snapshot` | `Snapshot` |
| `device` | `Device` 전체 (추가와 변경) |
| `device_removed` | `{"id"}` |
| `controller` | `ControllerStatus` |
| `commission` | `Commission` |

15초마다 주석 줄(`: ping`) 전송.

## 외부 도구 연결

기기를 이름으로 지정하고, 결과를 사람이 읽을 문장으로 받는 API. 연결 토큰이 있으면 도구 종류와 관계없이 사용 가능.

HTTP 상태 코드를 볼 수 없는 도구도 있으므로 응답 본문만으로 결과 확인 가능. iPhone의 단축어 앱이 그런 도구([조사](research/03-ios-shortcuts.md)).
도구가 오래 기다리지 않도록 서버는 기기 응답을 5초까지만 대기.

| 메서드와 경로 | 요청 | 응답 |
|---|---|---|
| `GET /api/integrations/devices` | 없음 | `{"devices":["거실 조명","플러그"]}` 조작할 수 있는 기기의 이름만 |
| `POST /api/integrations/command` | `{"device","action","value"?}` | `{"ok":true,"message":"거실 조명 켰습니다"}` |
| `GET /api/integrations/state?device=거실 조명` | 없음 | `{"ok":true,"message":"거실 조명 켜짐, 밝기 80%"}` |

- `device`는 이름이나 기기 ID. 이름은 공백(가운데 공백 포함), 대소문자, 유니코드 정규화(NFC) 차이를 무시하고 비교. `거실조명`으로도 `거실 조명` 검색 가능. 쿼리 문자열에는 URL 인코딩 필요
- `action`은 `Action` 값이나 한국어 `켜기`, `끄기`, `전환`
- `value`는 숫자나 숫자 문자열. 빈 문자열은 값 없음으로 처리
- `Accept: text/plain`이면 `message` 문장만 응답. 오류도 같음. 기기 목록은 문장이 없어서 항상 JSON
- 조작과 상태 응답에는 오류까지 포함해 항상 비지 않은 `message` 포함. 기기 목록의 성공 응답에는 `message` 없음. 설치된 iPhone 단축어가 이 키로 오류를 구분하기 때문
- 컨트롤러가 끊겨 있으면 기기를 찾기 전에 `ErrControllerDown` 응답
- 도어락은 상태 확인만 가능하고 조작은 불가. 웹 UI도 같음
