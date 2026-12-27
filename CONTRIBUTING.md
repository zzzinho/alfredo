# 기여 안내

[English](#contributing)

한 사람이 개발하는 PoC. 릴리스는 없고, 수정 대상은 `main`의 최신 커밋. 받을 기여의 범위와 답변 시점에 대해 정해 둔 규칙은 아직 없음.

## 버그 알리기

[GitHub 이슈](https://github.com/zzzinho/alfredo/issues)에 다음 내용 포함.

- 재현 방법, 기대한 결과, 실제 결과
- 커밋 해시와 운영체제
- 기기 문제라면 제품 이름, 가상 기기인지 실제 기기인지 여부

비밀번호, 토큰, 페어링 코드, 컨트롤러 저장소는 올리기 금지. 보안 취약점은 이슈 대신 [SECURITY.md](SECURITY.md)의 방법으로 신고.

## 개발

[Go](https://go.dev/dl/) 1.27.5 이상 필요. 실행 방법은 [README](README.md#가상-기기로-실행하기) 참고. 웹 화면(`web/static`)은 빌드 단계 없이 바이너리에 포함되므로, 고친 뒤 `go run`으로 다시 실행 필요.

- [설계와 결정 이유](docs/DESIGN.md)
- [HTTP API](docs/API.md)
- [조사 기록](docs/research)

## 확인

CI가 `main`의 push와 모든 PR에서 실행하는 검사. 마지막 두 검사에는 [Node.js](https://nodejs.org/)와 [Helm](https://helm.sh/docs/intro/install/) 필요.

```bash
gofmt -l .    # 출력이 없어야 통과
go vet ./...
go test -race ./...
for file in web/static/*.js; do node --input-type=module --check < "$file"; done
scripts/check-chart.sh
```

Postgres 저장소의 시험은 `ALFREDO_TEST_DATABASE_URL`이 없으면 건너뜀. CI에서는 항상 실행. 시험마다 데이터베이스를 따로 만들고 지우므로 시험 전용 서버의 관리자 계정 필요.

```bash
docker run -d --rm --name alfredo-test-pg -e POSTGRES_PASSWORD=test -p 127.0.0.1:55432:5432 postgres:16
until docker exec alfredo-test-pg pg_isready -q -h 127.0.0.1; do sleep 1; done
ALFREDO_TEST_DATABASE_URL=postgres://postgres:test@127.0.0.1:55432/postgres go test -race ./internal/pgstore/
docker stop alfredo-test-pg
```

컨트롤러까지 이어서 시험하는 `TestLive`는 CI에서 실행하지 않음. [가상 기기를 모두](README.md#조명-도어락-온도조절기-더하기) 새로 띄우고 등록하지 않은 상태에서 실행. 시험 중에 컨테이너를 내렸다가 다시 올리고, 가상 기기의 등록 상태도 변경.

```bash
docker compose up -d
ALFREDO_LIVE_MATTER_URL=ws://127.0.0.1:5580/ws ALFREDO_LIVE_SENSOR_URL=http://127.0.0.1:5581 go test -run TestLive ./internal/matterjs/
docker compose down -v
```

## 라이선스

따로 밝히지 않고 낸 기여에는 [Apache License 2.0](LICENSE)의 5조에 따라 같은 라이선스 적용.

---

# Contributing

Alfredo is a proof of concept developed by one person. There are no releases, and fixes go to the latest commit on `main`. There are no rules yet about which contributions are accepted or when to expect a reply.

## Report a bug

Open a [GitHub issue](https://github.com/zzzinho/alfredo/issues) and include:

- Steps to reproduce, what you expected, and what happened
- The commit hash and your operating system
- For a device problem, the product name and whether the device is virtual or real

Do not post passwords, tokens, pairing codes, or controller storage. Report security vulnerabilities as described in [SECURITY.md](SECURITY.md#security), not in an issue.

## Development

You need [Go](https://go.dev/dl/) 1.27.5 or later. The [README](README.en.md#try-it-with-virtual-devices) explains how to run Alfredo. The web UI in `web/static` has no build step and is embedded in the binary, so run `go run` again after you change it. The [design](docs/DESIGN.md), [HTTP API](docs/API.md), and [research notes](docs/research) are in Korean.

## Checks

CI runs these checks on every pull request and every push to `main`. The last two need [Node.js](https://nodejs.org/) and [Helm](https://helm.sh/docs/intro/install/).

```bash
gofmt -l .    # passes if it prints nothing
go vet ./...
go test -race ./...
for file in web/static/*.js; do node --input-type=module --check < "$file"; done
scripts/check-chart.sh
```

The tests for the Postgres store are skipped unless you set `ALFREDO_TEST_DATABASE_URL`. CI always runs them. Each test creates and drops its own database, so use an administrator account on a server that is only for tests.

```bash
docker run -d --rm --name alfredo-test-pg -e POSTGRES_PASSWORD=test -p 127.0.0.1:55432:5432 postgres:16
until docker exec alfredo-test-pg pg_isready -q -h 127.0.0.1; do sleep 1; done
ALFREDO_TEST_DATABASE_URL=postgres://postgres:test@127.0.0.1:55432/postgres go test -race ./internal/pgstore/
docker stop alfredo-test-pg
```

CI does not run `TestLive`, which also tests against the controller. Start [all the virtual devices](README.en.md#add-the-light-door-lock-and-thermostat) fresh and do not pair any of them. The test stops and restarts containers and changes the pairing state of the virtual devices.

```bash
docker compose up -d
ALFREDO_LIVE_MATTER_URL=ws://127.0.0.1:5580/ws ALFREDO_LIVE_SENSOR_URL=http://127.0.0.1:5581 go test -run TestLive ./internal/matterjs/
docker compose down -v
```

## License

Unless you state otherwise, contributions you submit are under the [Apache License 2.0](LICENSE), as described in its section 5.
