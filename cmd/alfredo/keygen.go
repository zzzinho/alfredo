package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/zzzinho/alfredo/internal/filestore"
)

const storeKeySize = 32

// command 는 서버를 띄우지 않는 명령이다. 앱이 여러 개면 키를 스스로 만들 수 없어 미리 만들어 나눠 준다.
func command(w io.Writer, args []string) error {
	switch {
	case slices.Equal(args, []string{"keygen", "store"}):
		key := make([]byte, storeKeySize)
		rand.Read(key)
		_, err := fmt.Fprintln(w, base64.StdEncoding.EncodeToString(key))
		return err
	case slices.Equal(args, []string{"keygen", "signing"}):
		file, err := filestore.NewSigningKeyFile()
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "%s\n", file)
		return err
	}
	return errors.New(`모르는 명령입니다. 서버는 인자 없이 시작합니다
  alfredo keygen store    ALFREDO_STORE_KEY 에 넣을 값
  alfredo keygen signing  ALFREDO_SIGNING_KEY_FILE 로 쓸 파일의 내용`)
}

// parseStoreKey 의 오류에는 값을 넣지 않는다.
func parseStoreKey(value string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value)) // Secret 을 파일로 만들면 줄바꿈이 붙기 쉽다
	if err != nil || len(key) != storeKeySize {
		return nil, errors.New("ALFREDO_STORE_KEY 에 `alfredo keygen store` 가 출력한 값을 넣어 주세요")
	}
	return key, nil
}
