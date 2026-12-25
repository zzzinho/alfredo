# 보안

[English](#security)

한 사람이 자기 집 네트워크나 VPN 안에서 쓰는 것이 전제. 인터넷에는 외부 도구 API의 경로 3개만, 토큰 서명을 확인하는 게이트웨이 뒤에서 공개 가능.

## 지키는 것

- 비밀번호 없이는 서버 시작 불가. 화면 파일, 로그인, 상태 확인(`/healthz`, `/readyz`)을 뺀 모든 경로에 로그인이나 토큰 필요
- 로그인에 다섯 번 이어서 실패한 주소는 5초에 한 번만 시도 가능
- 외부 연결 토큰의 권한은 기기 조회와 조작뿐. 기기 등록과 삭제, 이름 바꾸기, 토큰 관리는 불가
- 토큰 하나의 요청은 한꺼번에 60번, 그 뒤 1초에 1번으로 제한
- 32KB를 넘는 헤더 거절. 본문을 천천히 보내거나 응답을 1분 안에 읽지 않는 연결은 종료
- 토큰은 해시만 저장. Postgres에 저장하는 해시는 저장 키 없이는 만들거나 확인 불가. 원문은 만들 때 한 번만 표시
- 다른 사이트가 브라우저로 보낸 조작 요청 거절
- 외부 도구의 조작과 조회, 인증 실패, 로그인, 토큰과 기기의 변경을 서버 로그에 기록. 토큰 원문과 비밀번호는 기록하지 않음
- 도어락은 상태만 표시. 열거나 잠그는 기능 없음

## 지키지 않는 것

- **웹 화면과 로그인의 인터넷 공개**: 고려 대상 아님. 공개할 수 있는 것은 `/api/integrations/`의 `devices`, `state`, `command`뿐이며, 여는 방법과 조건은 [쿠버네티스 문서](docs/kubernetes.md#외부-도구-api만-인터넷에-열기) 참고
- **새어 나간 토큰**: 토큰에 만료 없음. 지울 때까지 누구나 그 토큰으로 기기 조작 가능
- **통신 암호화**: Alfredo는 HTTP만 사용. 같은 네트워크에서 엿보는 사람을 막으려면 VPN이나 HTTPS 프록시 필요
- **컨트롤러 포트**: Matter 컨트롤러 API에 인증 없음. 실제 기기에는 유닉스 소켓만 사용. `compose.yml`은 가상 기기 전용
- **서버 컴퓨터의 접근**: 데이터 폴더와 컨트롤러 저장소를 읽을 수 있는 사람은 차단 불가. 컨트롤러 저장소에 기기를 조작하는 키, 데이터 폴더에 토큰 서명 키 포함
- **Postgres의 쓰기 권한과 키**: Postgres에 쓸 수 있는 사람은 지운 토큰을 되살리거나 이름을 바꿔 다른 기기를 움직이게 할 수 있음. 저장 키까지 알면 토큰과 로그인도 직접 생성 가능. 비밀번호를 예전 값으로 되돌리면 그때의 로그인 가운데 30일이 지나지 않은 것도 되살아남. 저장 키와 토큰 서명 키는 Postgres와 그 백업 밖에 보관
- **사용자 구분**: 비밀번호를 아는 사람은 모두 같은 권한

## 취약점 신고

공개 이슈 대신 [GitHub의 비공개 신고](https://github.com/zzzinho/alfredo/security/advisories/new) 사용. 재현 방법과 커밋 해시 포함. 비밀번호, 토큰, 페어링 코드, 컨트롤러 저장소는 전송 금지. 수정 대상은 `main`의 최신 커밋.

---

# Security

Alfredo is built for one person on their own home network or VPN. The web UI and login are not designed to be exposed to the internet. Only the three paths `/api/integrations/devices`, `/api/integrations/state`, and `/api/integrations/command` can be, behind a gateway that checks token signatures, as described in [Deploy to Kubernetes](docs/kubernetes.en.md#expose-only-the-external-tool-api-to-the-internet). Tokens do not expire, so delete a leaked token in the web UI. Alfredo serves plain HTTP, and everyone who knows the password has the same access. The Matter controller's API has no authentication, so use a Unix socket with real devices. Keep the data folder and the controller storage secret. If you store state in Postgres, treat write access to that database like access to your devices, and keep the store key and the signing key out of the database and its backups.

Report vulnerabilities through [GitHub private vulnerability reporting](https://github.com/zzzinho/alfredo/security/advisories/new), not in a public issue. Include the steps to reproduce and the commit hash. Do not send passwords, tokens, pairing codes, or controller storage. Fixes go to the latest commit on `main`.
