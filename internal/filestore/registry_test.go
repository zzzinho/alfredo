package filestore

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zzzinho/alfredo/internal/home"
	"github.com/zzzinho/alfredo/internal/storetest"
)

func TestRegistry(t *testing.T) {
	storetest.TestRegistry(t, func(t *testing.T) home.Registry {
		r, err := NewRegistry(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return r
	})
}

func TestNewRegistryRejectsUnreadableLabels(t *testing.T) {
	tests := []struct{ name, content string }{
		{"깨진 JSON", "{"},
		{"fabric 을 나누지 않던 예전 모양", `{"1-1": "거실 조명"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "labels.json"), []byte(tt.content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := NewRegistry(dir); err == nil {
				t.Error("조용히 받아들였다. 다음 저장이 이름을 모두 지운다")
			}
		})
	}
}
