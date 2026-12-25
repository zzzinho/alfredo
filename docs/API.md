# HTTP API

웹 UI와 외부 도구가 쓰는 API. 외부 도구를 처음 연결한다면 [integrations.md](integrations.md) 먼저 참고. 기기 JSON의 모양은 `internal/home/home.go`의 `Device`가 기준.

## 공통 규칙

- 상태를 바꾸는 요청에는 GET 사용 불가
- 오류 응답은 항상 `{"ok": false, "message": "사람이 읽을 문장"}`이고 상태 코드도 일치
- `node_id`는 큰 정수라 문자열로 전달
- 조명의 `color`와 `color_temp`는 지금 빛나는 쪽 하나만 전달
- `net/http.CrossOriginProtection`을 모든 경로에 적용
- 응답을 1분 안에 읽지 않으면 연결 종료. SSE는 보낼 때마다 30초씩 새로 계산

| 오류 (`internal/home`) | 상태 코드 |
|---|---|
| `ErrInvalid` | 400 |
| 로그인 안 됨, 토큰 틀림 | 401 |
| `ErrNotFound` | 404 |
| `ErrNameTaken` | 409 |
| `ErrUnsupported` | 422 |
| `ErrRejected` | 502 |
| `ErrOffline`, `ErrControllerDown`, `ErrStoreDown` | 503 |
| `ErrTimeout` | 504 |
| 다른 사이트에서 온 요청 | 403 |
| 받지 않는 메서드 | 405 |
| 본문이 64KB 초과 | 413 |
| 헤더가 32KB 초과 | 431. JSON이 아닌 짧은 글로 응답 |
| 로그인 실패가 이어짐, 토큰 하나의 요청이 너무 많음 | 429 + `Retry-After` |
| 그 밖의 오류 | 500 |

### 저장소에 물어볼 수 없을 때

Postgres를 쓰는 서버가 토큰, 로그인, 이름을 Postgres에서 확인하지 못하면 503과 `저장소에 연결할 수 없습니다. 잠시 뒤 다시 시도해 주세요`로 응답(`ErrStoreDown`). 확인하지 못한 요청은 허용하지 않고, 401이나 404로 답하지도 않음.

로그아웃도 이때는 503으로 실패하고 쿠키가 남음. 로그인이 풀리지 않은 상태이므로 잠시 뒤 다시 로그아웃 필요. 열려 있던 SSE는 1분 동안 계속 확인하지 못하면 종료.

## 인증

| 대상 | 방법 | 닿는 경로 |
|---|---|---|
| 웹 UI | 비밀번호 하나로 로그인한 세션 쿠키 `alfredo_session` (`HttpOnly`, `SameSite=Lax`) | 아래 "웹 UI" 전체 |
| 외부 도구 | 연결 토큰 `X-Alfredo-Token: <토큰>` 또는 `Authorization: Bearer <토큰>` | `/api/integrations/*`만 |

`X-Alfredo-Token`이 있으면 비어 있거나 틀려도 `Authorization`은 보지 않음. 게이트웨이가 검사한 토큰과 서버가 믿는 토큰이 같아야 하기 때문.

연결 토큰은 32바이트 난수이고 서버에는 해시만 저장. 파일에는 SHA-256, Postgres에는 저장 키를 쓴 HMAC-SHA512. 원문은 만들 때 한 번만 표시.
`ALFREDO_PUBLIC_URL`이 있으면 새 토큰은 같은 크기의 난수를 담은 ES256 JWT. 서명은 앞단 게이트웨이가 가짜 토큰을 거르는 용도이고, 서버의 기준은 이때도 저장된 해시뿐. 그래서 지운 토큰은 서명이 맞아도 바로 401. 지우기 전에 보내기 시작한 조작 요청도 본문이 늦게 끝나면 실행하지 않고 401. 만료 시각은 없음.

| JWT 필드 | 값 |
|---|---|
| header | `alg: ES256`, `typ: JWT`, `kid` |
| `iss` | `alfredo` |
| `aud` | `[공개 주소의 호스트]` |
| `sub` | 토큰 ID |
| `iat` | 만든 시각 |
| `jti` | 256비트 난수 |

연결 토큰으로는 등록, 삭제, 이름 바꾸기, 토큰 관리 불가.

인증 없이 닿는 경로: `GET /healthz`, `GET /readyz`, 정적 파일(`/`, `/app.js`, `/alfredo.shortcut` 등), `POST /api/login`.

### 상태 확인 경로

| 경로 | 200인 때 |
|---|---|
| `GET /healthz` | 서버가 떠 있으면 항상. 컨트롤러와 Postgres는 보지 않음 |
| `GET /readyz` | 컨트롤러에 한 번 연결되고 저장된 기기 이름까지 읽은 뒤부터. Postgres를 쓰면 Postgres에 한 번 연결해 표를 확인하는 것까지 필요. 그 전에는 503 |

`/readyz`는 컨트롤러를 30초까지만 기다리고, 그 뒤에는 연결되지 않았어도 200. 컨트롤러에 연결됐는데 저장된 이름을 읽지 못했으면 30초가 지나도 503. 이름을 읽기 전에는 기기가 목록에 나오지 않고, 기기를 찾거나 조작하면 404가 아니라 503. 한 번 200이 되면 나중에 연결이 끊겨도 503으로 돌아가지 않음.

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
| `POST /api/commissions` | `{"code"}` (수동 코드 또는 `MT:` QR 문자열) | 202 `Commission`. 진행은 SSE로 전달. 시작 전 확인은 아래 참고 |
| `GET /api/tokens` | 없음 | `{"tokens":[{"id","name","created_at","last_used_at"}]}`. 쓴 적이 없으면 `last_used_at`은 `null`. `ALFREDO_PUBLIC_URL`이 있으면 `public_url`도 포함 |
| `POST /api/tokens` | `{"name"}` | 201 `{"id","name","created_at","token"}` |
| `DELETE /api/tokens/{id}` | 없음 | 200 `{"ok":true}` |

### 기기 등록 전 확인

`POST /api/commissions`는 작업을 만들기 전에 컨트롤러 연결과 코드를 확인. 보통 바로 끝나고 로그인 확인까지 최대 19.5초 소요. 확인하는 동안 요청이 끊겨도 등록은 계속 진행.

| 상황 | 응답 |
|---|---|
| 다른 등록이 확인 중이거나 진행 중 | 기다리지 않고 400 |
| 컨트롤러가 끊겨 있음 | 바로 재접속하고 최대 9초 대기. 연결되면 등록을 이어 가고, 안 되면 503 |
| 해석할 수 없는 코드 (검사 숫자가 틀린 코드 포함) | 400 |
| Alfredo에 등록할 때 쓴 코드이고 그 기기가 응답 중 | 400. 문장에 기기의 현재 이름 포함 |
| 컨트롤러가 6초 안에 코드를 해석하지 못함 | 202. 확인을 건너뛰고 등록 진행 |
| 그 밖의 경우 | 202. 최대 120초 동안 기기 탐색 |

이미 등록한 기기를 알아보기 위해 등록에 성공한 코드의 해시를 데이터 폴더의 `pairings.json`이나 Postgres에 저장. 기기를 삭제하면 해시도 삭제. 해시가 없거나 기기가 오프라인이면 확인 불가. 이 기록이 생기기 전이나 파일에서 Postgres로 옮기기 전에 등록한 기기에는 해시가 없음.

다른 앱에만 등록했거나 등록 대기 상태가 아닌 기기는 미리 확인 불가. 컨트롤러(1.6.2)의 탐색 명령이 등록 대기 중인 기기만 알려 주기 때문. 이런 기기는 탐색 시간이 지난 뒤 실패로 표시.

### 등록 결과를 모를 때

등록 도중 컨트롤러와 연결이 끊기거나, 제한 시간이 지나거나, 등록을 시작한 앱이 종료돼도 컨트롤러는 등록을 계속할 수 있음. 그래서 바로 실패로 끝내지 않고, 시작한 때부터 최대 4분 동안 `running`으로 유지. 그동안 새 등록은 400.

4분이 지나면 `failed`로 바뀌고 `message`는 "등록 결과를 받지 못했습니다"로 시작. 기기가 목록에 있으면 등록된 것이고, 없으면 기기를 등록 대기 상태로 되돌린 뒤 다시 시도.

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
요청은 토큰마다 한꺼번에 60번까지 가능하고 1초에 1번씩 회복. 세 경로를 합쳐서 세며, 넘으면 기기에 보내지 않고 429 응답. 파일 저장이면 서버를 다시 시작할 때 처음부터 다시 계산. Postgres를 쓰면 모든 앱의 요청을 합쳐 세고, 다시 시작해도 유지.

| 메서드와 경로 | 요청 | 응답 |
|---|---|---|
| `GET /api/integrations/devices` | 없음 | `{"devices":["거실 조명","플러그"]}` 조작할 수 있는 기기의 이름만 |
| `POST /api/integrations/command` | `{"device","action","value"?}` | `{"ok":true,"message":"거실 조명 켰습니다"}` |
| `GET /api/integrations/state?device=거실 조명` | 없음 | `{"ok":true,"message":"거실 조명 켜짐, 밝기 80%"}` |

- `device`는 이름이나 기기 ID. 이름은 공백(가운데 공백 포함), 대소문자, 유니코드 정규화(NFC) 차이를 무시하고 비교. `거실조명`으로도 `거실 조명` 검색 가능. 쿼리 문자열에는 URL 인코딩 필요
- 새 기기는 이름이 저장된 뒤부터 이름으로 지정 가능. 보통 곧바로 저장되고, 그 전에는 404
- `action`은 `Action` 값이나 한국어 `켜기`, `끄기`, `전환`
- `value`는 숫자나 숫자 문자열. 빈 문자열은 값 없음으로 처리
- `Accept: text/plain`이면 `message` 문장만 응답. 오류도 같음. 기기 목록은 문장이 없어서 항상 JSON
- 조작과 상태 응답에는 오류까지 포함해 항상 비지 않은 `message` 포함. 기기 목록의 성공 응답에는 `message` 없음. 설치된 iPhone 단축어가 이 키로 오류를 구분하기 때문
- 컨트롤러가 끊겨 있으면 기기를 찾기 전에 `ErrControllerDown` 응답
- 도어락은 상태 확인만 가능하고 조작은 불가. 웹 UI도 같음
