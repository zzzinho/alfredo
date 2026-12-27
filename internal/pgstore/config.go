package pgstore

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Config 의 시간은 0이면 기본값이다.
type Config struct {
	URL      string // postgres://사용자:비밀번호@호스트:포트/데이터베이스?sslmode=verify-full&sslrootcert=...
	Key      []byte // 저장 키. KeySize 바이트
	Password string // 웹 로그인 비밀번호. 바꾸면 세션이 모두 무효가 된다
	Log      *slog.Logger

	Timeout        time.Duration // 메서드 호출 하나가 Postgres 를 기다리는 시간
	ConnectTimeout time.Duration // 접속 한 번에 쓰는 시간이자 다시 접속하는 간격
	PingEvery      time.Duration // LISTEN 연결이 살아 있는지 확인하는 간격
}

const KeySize = 32

func (c Config) withDefaults() Config {
	c.Log = cmp.Or(c.Log, slog.Default())
	c.Timeout = cmp.Or(c.Timeout, 1500*time.Millisecond)
	c.ConnectTimeout = cmp.Or(c.ConnectTimeout, time.Second)
	c.PingEvery = cmp.Or(c.PingEvery, 10*time.Second)
	return c
}

// connConfig 의 오류에는 주소를 담지 않는다. 주소를 잘못 쓰면 비밀번호가 어느 자리에든 들어갈 수 있다.
func (c Config) connConfig() (*pgx.ConnConfig, error) {
	settings, err := parseURL(c.URL)
	if err != nil {
		return nil, err
	}
	var conn strings.Builder
	for k, v := range settings {
		fmt.Fprintf(&conn, "%s='%s' ", k, strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(v))
	}
	cc, err := pgx.ParseConfig(conn.String())
	if e, ok := errors.AsType[*fs.PathError](err); ok {
		return nil, fmt.Errorf("데이터베이스 인증서 파일: %w", e)
	}
	if err != nil {
		return nil, errors.New("데이터베이스 주소나 인증서 파일, PGSERVICE 설정이 올바르지 않습니다")
	}
	cc.ConnectTimeout = c.ConnectTimeout
	cc.RuntimeParams = map[string]string{
		"application_name": "alfredo",
		// 서버나 계정의 기본값이 더 엄격하면 동시 요청에서 토큰 확인이 실패한다.
		"default_transaction_isolation": "read committed",
		// 앱이 포기한 문장이 뒤늦게 실행되거나, 사라진 앱이 잠금을 계속 쥐지 않게 한다.
		"statement_timeout":                   strconv.FormatInt(c.Timeout.Milliseconds(), 10),
		"idle_in_transaction_session_timeout": "5000",
		// 갑자기 꺼진 컴퓨터의 연결이 Postgres 에 두 시간 넘게 남아 연결 수를 채우지 않게 한다. 유닉스 소켓에서는 무시된다.
		"tcp_keepalives_idle":     "60",
		"tcp_keepalives_interval": "10",
		"tcp_keepalives_count":    "3",
	}
	return cc, nil
}

func parseURL(raw string) (map[string]string, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Opaque != "" || u.Fragment != "" {
		return nil, errors.New("데이터베이스 주소는 postgres://사용자:비밀번호@호스트:포트/데이터베이스 모양이어야 합니다. 비밀번호의 특수 문자는 퍼센트 인코딩해 주세요")
	}
	password, _ := u.User.Password()
	// pgx 는 빠진 값을 환경 변수, 서비스 파일, 홈 폴더에서 채운다. 검사한 주소와 접속하는 주소가 같도록 모두 적는다.
	settings := map[string]string{
		"host": u.Hostname(), "port": cmp.Or(u.Port(), "5432"), "database": strings.TrimPrefix(u.Path, "/"),
		"user": u.User.Username(), "password": password, "passfile": "", "connect_timeout": "0",
		"sslmode": "", "sslrootcert": "", "sslcert": "", "sslkey": "", "sslpassword": "",
		"sslcertmode": "allow", "sslsni": "1", "sslnegotiation": "postgres",
		// 읽기 전용인 복제본에 붙으면 그 연결을 풀에 두고 계속 실패한다.
		"target_session_attrs": "read-write", "channel_binding": "prefer", "require_auth": "",
		"min_protocol_version": "", "max_protocol_version": "",
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, errors.New("데이터베이스 주소의 ? 뒤가 올바르지 않습니다")
	}
	for k, v := range query {
		switch k {
		case "host", "sslmode", "sslrootcert", "sslcert", "sslkey":
			if len(v) == 1 && (k != "host" || settings["host"] == "") {
				settings[k] = v[0]
				continue
			}
		}
		return nil, errors.New("데이터베이스 주소의 ? 뒤에는 sslmode, sslrootcert, sslcert, sslkey 와 유닉스 소켓 폴더인 host 를 한 번씩만 쓸 수 있습니다")
	}
	if settings["host"] == "" || settings["user"] == "" || settings["database"] == "" {
		return nil, errors.New("데이터베이스 주소에 호스트, 사용자, 데이터베이스 이름이 모두 있어야 합니다")
	}
	if strings.Contains(settings["host"], ",") {
		return nil, errors.New("데이터베이스 주소에는 호스트를 하나만 쓸 수 있습니다")
	}
	if isLocal(settings["host"]) {
		settings["sslmode"] = cmp.Or(settings["sslmode"], "disable")
	} else if settings["sslmode"] != "verify-full" {
		return nil, errors.New("다른 컴퓨터의 데이터베이스에는 sslmode=verify-full 로만 연결합니다")
	}
	return settings, nil
}

func isLocal(host string) bool {
	addr, _ := netip.ParseAddr(host)
	return host == "localhost" || strings.HasPrefix(host, "/") || addr.IsLoopback()
}
