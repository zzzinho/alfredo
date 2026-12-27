package web_test

import (
	"bytes"
	"io/fs"
	"testing"

	"github.com/zzzinho/alfredo/web"
)

func TestShortcutsAreSigned(t *testing.T) {
	tests := []struct{ name, file string }{
		{"기기 조작", "alfredo.shortcut"},
		{"기기 켜기", "alfredo-on.shortcut"},
		{"기기 끄기", "alfredo-off.shortcut"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := fs.ReadFile(web.Static(), tt.file)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.HasPrefix(data, []byte("AEA1")) {
				t.Errorf("%s 는 서명된 단축어가 아니다", tt.file)
			}
		})
	}
}
