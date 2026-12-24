// Package jsonfile 은 작은 설정 데이터를 JSON 파일 하나로 읽고 쓴다.
package jsonfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
)

// Load 는 path 를 v 로 읽는다. 파일이 없으면 v 를 그대로 둔다.
func Load(path string, v any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s 의 내용을 읽을 수 없습니다. 내용을 고치거나, 파일을 다른 곳으로 옮기고 새로 시작해 주세요: %w", path, err)
	}
	return nil
}

// Save 는 같은 폴더의 임시 파일에 쓴 뒤 이름을 바꾼다. 쓰다가 죽거나 전원이 꺼져도 이전 내용이 남는다.
// 오류를 돌려주면 파일은 바뀌지 않았다.
func Save(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*") // 권한 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	// 이름은 이미 바뀌었다. 여기서 실패를 돌려주면 호출자가 지운 토큰을 메모리에 남겨 계속 받아 준다.
	if err := syncDir(filepath.Dir(path)); err != nil {
		slog.Error("저장한 파일을 디스크에 확정하지 못했습니다. 지금 전원이 꺼지면 이전 내용으로 돌아갈 수 있습니다", "path", path, "err", err)
	}
	return nil
}

// syncDir 가 없으면 전원이 꺼질 때 이름을 바꾼 것이 사라질 수 있다.
func syncDir(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
