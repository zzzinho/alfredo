package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zzzinho/alfredo/internal/filestore"
)

func keygen(t *testing.T, what string) string {
	t.Helper()
	var out bytes.Buffer
	if err := command(&out, []string{"keygen", what}); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestKeygenMakesUsableKeys(t *testing.T) {
	store := keygen(t, "store")
	if _, err := parseStoreKey(store); err != nil || strings.Count(store, "\n") != 1 {
		t.Errorf("저장 키 = %q, %v", store, err)
	}
	if store == keygen(t, "store") {
		t.Error("저장 키가 매번 같다")
	}

	signing := keygen(t, "signing")
	path := filepath.Join(t.TempDir(), "signing-key.json")
	if err := os.WriteFile(path, []byte(signing), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := filestore.ReadSigningKey(path); err != nil {
		t.Errorf("만든 서명 키를 읽지 못했다: %v", err)
	}
	if signing == keygen(t, "signing") {
		t.Error("서명 키가 매번 같다")
	}
}

func TestUnknownCommandShowsUsage(t *testing.T) {
	for _, args := range [][]string{{"keygen"}, {"keygen", "password"}, {"serve"}, {"keygen", "store", "x"}} {
		var out bytes.Buffer
		if err := command(&out, args); err == nil || !strings.Contains(err.Error(), "alfredo keygen store") || out.Len() > 0 {
			t.Errorf("%q: err = %v, 출력 = %q", args, err, out.String())
		}
	}
}

func TestParseStoreKey(t *testing.T) {
	good := strings.Repeat("A", 43) + "="
	tests := []struct {
		name, value string
		ok          bool
	}{
		{"32바이트의 base64", good, true},
		{"끝에 줄바꿈이 붙은 값", good + "\n", true},
		{"빈 값", "", false},
		{"짧은 키", "c2VjcmV0LXZhbHVl", false},
		{"base64 가 아닌 값", "secret-value!", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseStoreKey(tt.value)
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v", err)
			}
			if err != nil && tt.value != "" && strings.Contains(err.Error(), tt.value) {
				t.Errorf("오류에 값이 있다: %v", err)
			}
		})
	}
}
