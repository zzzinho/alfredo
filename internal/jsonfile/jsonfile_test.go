package jsonfile_test

import (
	"bytes"
	"log"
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

func TestSave(t *testing.T) {
	tests := []struct {
		name string
		dir  os.FileMode
		log  string // 로그에 있어야 하는 글. 비우면 로그가 없어야 한다
	}{
		{"내용을 바꾸고 폴더까지 디스크에 확정한다", 0o700, ""},
		{"폴더를 확정하지 못해도 바뀐 내용은 저장된 것이고 로그로 알린다", 0o300, "디스크에 확정하지 못했습니다"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.dir&0o400 == 0 && os.Geteuid() == 0 {
				t.Skip("root 는 폴더 권한에 막히지 않는다")
			}
			var logs bytes.Buffer
			out := log.Writer()
			log.SetOutput(&logs)
			t.Cleanup(func() { log.SetOutput(out) })
			dir := t.TempDir()
			path := filepath.Join(dir, "tokens.json")
			if err := jsonfile.Save(path, "이전"); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(dir, tt.dir); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(dir, 0o700) })

			if err := jsonfile.Save(path, "새 내용"); err != nil {
				t.Errorf("err = %v", err)
			}
			var got string
			if err := jsonfile.Load(path, &got); err != nil || got != "새 내용" {
				t.Errorf("저장된 내용 = %q, err = %v", got, err)
			}
			if !strings.Contains(logs.String(), tt.log) || (tt.log == "") != (logs.Len() == 0) {
				t.Errorf("로그 = %q, 원하는 값 = %q", logs.String(), tt.log)
			}
		})
	}
}
