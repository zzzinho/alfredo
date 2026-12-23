package jsonfile_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zzzinho/alfredo/internal/jsonfile"
)

func TestLoadNamesUnreadableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	if err := os.WriteFile(path, []byte(`{"tokens": [`), 0o600); err != nil {
		t.Fatal(err)
	}
	var v any
	if err := jsonfile.Load(path, &v); err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("err = %v, 어느 파일인지 알 수 없다", err)
	}
}
