package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartWithStores(t *testing.T) {
	const (
		database = "postgres://alfredo:s3cret@127.0.0.1:1/alfredo"
		public   = "https://alfredo-api.example.com"
	)
	storeKey := strings.TrimSpace(keygen(t, "store"))
	keyFile := filepath.Join(t.TempDir(), "signing-key.json")
	if err := os.WriteFile(keyFile, []byte(keygen(t, "signing")), 0o600); err != nil {
		t.Fatal(err)
	}
	type env = map[string]string
	tests := []struct {
		name    string
		env     env
		refused string // 오류에 있어야 하는 글. 비우면 시작한다
	}{
		{"Postgres 가 꺼져 있어도 시작해서 기다린다", env{"ALFREDO_DATABASE_URL": database, "ALFREDO_STORE_KEY": storeKey}, ""},
		{"Postgres 와 공개 주소와 서명 키", env{"ALFREDO_DATABASE_URL": database, "ALFREDO_STORE_KEY": storeKey, "ALFREDO_PUBLIC_URL": public, "ALFREDO_SIGNING_KEY_FILE": keyFile}, ""},
		{"파일 저장에서도 서명 키 파일을 따로 줄 수 있다", env{"ALFREDO_PUBLIC_URL": public, "ALFREDO_SIGNING_KEY_FILE": keyFile}, ""},

		{"저장 키가 없으면 거부한다", env{"ALFREDO_DATABASE_URL": database}, "ALFREDO_STORE_KEY"},
		{"데이터베이스 주소를 빠뜨리면 파일로 시작하지 않는다", env{"ALFREDO_STORE_KEY": storeKey}, "ALFREDO_DATABASE_URL"},
		{"암호화하지 않는 원격 데이터베이스는 거부한다", env{"ALFREDO_DATABASE_URL": "postgres://alfredo:s3cret@db.example.com/alfredo", "ALFREDO_STORE_KEY": storeKey}, "verify-full"},
		{"Postgres 에서는 서명 키를 스스로 만들지 않는다", env{"ALFREDO_DATABASE_URL": database, "ALFREDO_STORE_KEY": storeKey, "ALFREDO_PUBLIC_URL": public}, "ALFREDO_SIGNING_KEY_FILE"},
		{"서명 키 파일이 없으면 거부한다", env{"ALFREDO_DATABASE_URL": database, "ALFREDO_STORE_KEY": storeKey, "ALFREDO_PUBLIC_URL": public, "ALFREDO_SIGNING_KEY_FILE": "/없음.json"}, "/없음.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for k, v := range (env{
				"ALFREDO_ADDR": "127.0.0.1:0", "ALFREDO_MATTER_URL": "ws://127.0.0.1:1/ws", "ALFREDO_DATA_DIR": dir, "ALFREDO_PASSWORD": "test",
				"ALFREDO_DATABASE_URL": "", "ALFREDO_STORE_KEY": "", "ALFREDO_PUBLIC_URL": "", "ALFREDO_SIGNING_KEY_FILE": "",
			}) {
				t.Setenv(k, v)
			}
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel() // 시작하자마자 끝낸다
			err := run(ctx)
			if tt.refused == "" && err != nil || tt.refused != "" && (err == nil || !strings.Contains(err.Error(), tt.refused)) {
				t.Fatalf("err = %v, 원하는 글 = %q", err, tt.refused)
			}
			if err != nil {
				for _, secret := range []string{"s3cret", storeKey} {
					if strings.Contains(err.Error(), secret) {
						t.Errorf("오류에 비밀이 있다: %v", err)
					}
				}
			}
			if files, _ := os.ReadDir(dir); len(files) > 0 {
				t.Errorf("데이터 폴더에 파일을 만들었다: %v", files)
			}
		})
	}
}
