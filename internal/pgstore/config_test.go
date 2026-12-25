package pgstore

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestNewRefusesUnsafeConfig(t *testing.T) {
	key := make([]byte, KeySize)
	tests := []struct {
		name string
		c    Config
		ok   bool
	}{
		{"다른 컴퓨터는 verify-full", Config{URL: "postgres://user1:s3cret@db.test/data1?sslmode=verify-full"}, true},
		{"루프백은 TLS 없이", Config{URL: "postgres://user1:s3cret@127.0.0.1:5432/data1"}, true},
		{"IPv6 루프백", Config{URL: "postgres://user1:s3cret@[::1]/data1"}, true},
		{"유닉스 소켓", Config{URL: "postgres://user1:s3cret@/data1?host=/run/postgresql"}, true},

		{"sslmode 가 없음", Config{URL: "postgres://user1:s3cret@db.test/data1"}, false},
		{"이름을 확인하지 않는 verify-ca", Config{URL: "postgres://user1:s3cret@db.test/data1?sslmode=verify-ca"}, false},
		{"sslmode 를 두 번", Config{URL: "postgres://user1:s3cret@db.test/data1?sslmode=verify-full&sslmode=disable"}, false},
		{"루프백 뒤에 숨은 두 번째 호스트", Config{URL: "postgres://user1:s3cret@localhost:5432,db.test:5432/data1"}, false},
		{"퍼센트 인코딩으로 숨은 두 번째 호스트", Config{URL: "postgres://user1:s3cret@/data1?host=/run%2Cdb.test"}, false},
		{"? 뒤의 host 로 바꿔치기", Config{URL: "postgres://user1:s3cret@localhost/data1?host=db.test"}, false},
		{"루프백처럼 보이는 이름", Config{URL: "postgres://user1:s3cret@127.0.0.1.db.test/data1"}, false},
		{"서비스 파일", Config{URL: "postgres://user1:s3cret@localhost/data1?service=x"}, false},
		{"호스트가 없음", Config{URL: "postgres://user1:s3cret@/data1"}, false},
		{"사용자가 없음", Config{URL: "postgres://localhost/data1"}, false},
		{"인코딩하지 않은 비밀번호", Config{URL: "postgres://user1:s3cret/#?@localhost/data1"}, false},
		{"포트 자리에 들어간 비밀번호", Config{URL: "postgres://localhost:s3cret/data1"}, false},
		{"키워드 형식", Config{URL: "host=localhost user=user1 password=s3cret"}, false},
		{"주소가 비어 있음", Config{}, false},
		{"없는 CA 파일", Config{URL: "postgres://user1:s3cret@db.test/data1?sslmode=verify-full&sslrootcert=/없음"}, false},
		{"짧은 키", Config{URL: "postgres://user1:s3cret@localhost/data1", Key: key[1:]}, false},
		{"빈 비밀번호", Config{URL: "postgres://user1:s3cret@localhost/data1", Password: "-"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.c.Key == nil {
				tt.c.Key = key
			}
			tt.c.Password = map[string]string{"": "hunter22", "-": ""}[tt.c.Password]
			_, err := New(tt.c)
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v", err)
			}
			for _, secret := range []string{"s3cret", "user1", "db.test", "data1", "hunter22"} {
				if strings.Contains(fmt.Sprintf("%v %+v", err, err), secret) {
					t.Errorf("오류에 %q 가 있다: %v", secret, err)
				}
			}
		})
	}
}

// 검사한 주소와 접속하는 주소가 달라지면 verify-full 검사가 소용없다.
func TestEnvironmentCannotRedirect(t *testing.T) {
	home := t.TempDir()
	service := filepath.Join(home, "service.conf")
	if err := os.WriteFile(service, []byte("[x]\nhost=evil.test\nport=1\nsslmode=disable\nuser=evil\npassword=evil\ndbname=evil\nsslrootcert=/evil\noptions=-c search_path=evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"HOME": home, "PGHOST": "evil.test,evil2.test", "PGHOSTADDR": "192.0.2.1", "PGPORT": "1", "PGUSER": "evil", "PGPASSWORD": "evil",
		"PGDATABASE": "evil", "PGSSLMODE": "disable", "PGSSLROOTCERT": "/evil", "PGSSLCERT": "/evil", "PGSSLKEY": "/evil",
		"PGSSLNEGOTIATION": "direct", "PGOPTIONS": "-c default_transaction_isolation=serializable", "PGSERVICE": "x", "PGSERVICEFILE": service,
		"PGTARGETSESSIONATTRS": "standby", "PGCONNECT_TIMEOUT": "99", "PGPASSFILE": "/evil", "PGREQUIREAUTH": "none", "PGSSLCERTMODE": "require",
	} {
		t.Setenv(k, v)
	}
	c, err := Config{URL: "postgres://user1@db.test/data1?sslmode=verify-full"}.withDefaults().connConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(c.Host, c.Port, c.User, c.Password, c.Database, len(c.Fallbacks), c.ConnectTimeout, c.RequireAuth, c.SSLCertMode, c.SSLNegotiation); got !=
		fmt.Sprint("db.test", 5432, "user1", "", "data1", 0, time.Second, "", "allow", "postgres") {
		t.Errorf("접속 설정이 바뀌었다: %s", got)
	}
	if c.TLSConfig == nil || c.TLSConfig.InsecureSkipVerify || c.TLSConfig.ServerName != "db.test" || c.TLSConfig.RootCAs != nil {
		t.Errorf("인증서를 끝까지 확인하지 않는다: %+v", c.TLSConfig)
	}
	if reflect.ValueOf(c.ValidateConnect).Pointer() != reflect.ValueOf(pgconn.ValidateConnectTargetSessionAttrsReadWrite).Pointer() {
		t.Error("환경 변수가 복제본을 거르는 검사를 바꿨다")
	}
	if c.RuntimeParams["options"] != "" || c.RuntimeParams["default_transaction_isolation"] != "read committed" {
		t.Errorf("환경 변수가 세션 설정을 바꿨다: %v", c.RuntimeParams)
	}
}

// 갑자기 꺼진 컴퓨터의 앱은 연결을 닫지 못한다. Postgres 가 스스로 알아채야 연결 수가 차지 않는다.
func TestPostgresNoticesVanishedApps(t *testing.T) {
	url := os.Getenv("ALFREDO_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("ALFREDO_TEST_DATABASE_URL 이 없다")
	}
	c, err := Config{URL: url}.withDefaults().connConfig()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pgx.ConnectConfig(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(t.Context())
	var got string
	err = conn.QueryRow(t.Context(), `SELECT concat_ws(' ', current_setting('tcp_keepalives_idle'),
		current_setting('tcp_keepalives_interval'), current_setting('tcp_keepalives_count'))`).Scan(&got)
	if want := "60 10 3"; err != nil || got != want {
		t.Errorf("연결 확인 = %q %v, 원하는 값 = %q", got, err, want)
	}
}

func TestDenialsAreBounded(t *testing.T) {
	var d denials
	for i := range maxDenied + 100 {
		d.remember(fmt.Sprint(i), denial{unknown: true}, time.Minute, 0)
	}
	if len(d.byMAC) > maxDenied {
		t.Errorf("틀린 토큰을 %d개 기억한다", len(d.byMAC))
	}
	if _, epoch := d.find("x"); epoch != 0 {
		t.Fatal("epoch 이 바뀌었다")
	}
	d.forget()
	d.remember("x", denial{unknown: true}, time.Minute, 0)
	if v, _ := d.find("x"); v.unknown {
		t.Error("토큰이 바뀌기 전에 물어본 답을 기억했다")
	}
}
