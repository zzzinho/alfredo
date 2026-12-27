package filestore_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zzzinho/alfredo/internal/filestore"
)

func TestMissingSigningKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signing-key.json")
	if _, err := filestore.ReadSigningKey(path); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("없는 파일 읽기: err = %v, 어느 파일이 없는지 알려야 한다", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("읽기만 했는데 파일이 생겼다: %v", err)
	}
	made, err := filestore.OpenSigningKey(path)
	if err != nil {
		t.Fatal(err)
	}
	read, err := filestore.ReadSigningKey(path)
	if err != nil || !read.Equal(made) {
		t.Errorf("만든 키를 다시 읽지 못했다: %v", err)
	}
}

func TestSigningKeyFile(t *testing.T) {
	encode := func(key any) string {
		der, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(map[string][]byte{"pkcs8": der})
		return string(b)
	}
	p256, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	good := encode(p256)
	tests := []struct {
		name, content string
		ok            bool
	}{
		{"저장된 키를 쓴다", good, true},
		{"빈 파일은 거부한다", "", false},
		{"반만 남은 파일은 거부한다", good[:len(good)/2], false},
		{"키가 없는 JSON 은 거부한다", "{}", false},
		{"base64 가 깨진 키는 거부한다", strings.Replace(good, `"pkcs8":"M`, `"pkcs8":"!`, 1), false},
		{"다른 곡선의 키는 거부한다", encode(p384), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "signing-key.json")
			if err := os.WriteFile(path, []byte(tt.content), 0o600); err != nil {
				t.Fatal(err)
			}
			key, err := filestore.OpenSigningKey(path)
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v", err)
			}
			if after, _ := os.ReadFile(path); string(after) != tt.content {
				t.Error("있던 파일을 덮어썼다")
			}
			if tt.ok {
				if !key.Equal(p256) {
					t.Error("저장된 키와 다르다")
				}
				return
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("err = %v, 어느 파일인지 알 수 없다", err)
			}
			var secret struct{ PKCS8 string }
			json.Unmarshal([]byte(tt.content), &secret)
			for _, s := range []string{secret.PKCS8, good[10 : len(good)/2]} {
				if s != "" && strings.Contains(err.Error(), s) {
					t.Errorf("오류에 키가 있다: %v", err)
				}
			}
		})
	}
}
