package filestore

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/zzzinho/alfredo/internal/jsonfile"
)

type signingKeyFile struct {
	PKCS8 []byte `json:"pkcs8"`
}

// OpenSigningKey 는 파일이 없을 때만 새로 만든다. 깨진 파일을 덮어쓰면 만들어 둔 토큰이 모두 게이트웨이에서 막힌다.
func OpenSigningKey(path string) (*ecdsa.PrivateKey, error) {
	key, err := loadSigningKey(path)
	if key != nil || err != nil {
		return key, err
	}
	key, f, err := newSigningKey()
	if err != nil {
		return nil, err
	}
	if err := jsonfile.Save(path, f); err != nil {
		return nil, fmt.Errorf("filestore: 서명 키: %w", err)
	}
	return key, nil
}

// NewSigningKeyFile 은 새 키를 담은 파일의 내용이다.
func NewSigningKeyFile() ([]byte, error) {
	_, f, err := newSigningKey()
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(f, "", "  ")
}

func newSigningKey() (*ecdsa.PrivateKey, signingKeyFile, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, signingKeyFile{}, fmt.Errorf("filestore: 서명 키: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, signingKeyFile{}, fmt.Errorf("filestore: 서명 키: %w", err)
	}
	return key, signingKeyFile{der}, nil
}

// ReadSigningKey 는 파일이 없으면 실패한다. 앱이 여러 개일 때 저마다 키를 만들면 서로의 토큰이 게이트웨이에서 막힌다.
func ReadSigningKey(path string) (*ecdsa.PrivateKey, error) {
	key, err := loadSigningKey(path)
	if key == nil && err == nil {
		return nil, fmt.Errorf("filestore: 서명 키: %s 파일이 없습니다", path)
	}
	return key, err
}

// loadSigningKey 는 파일이 없으면 nil, nil 이다.
func loadSigningKey(path string) (*ecdsa.PrivateKey, error) {
	if path == "" {
		return nil, errors.New("filestore: 서명 키: 파일 경로가 비어 있습니다")
	}
	var f *signingKeyFile
	if err := jsonfile.Load(path, &f); err != nil {
		return nil, fmt.Errorf("filestore: 서명 키: %w", err)
	}
	if f == nil {
		return nil, nil
	}
	parsed, _ := x509.ParsePKCS8PrivateKey(f.PKCS8)
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, fmt.Errorf("filestore: 서명 키: %s 에 P-256 개인 키가 없습니다. 백업을 되돌리거나, 파일을 다른 곳으로 옮기고 새로 시작해 주세요", path)
	}
	return key, nil
}
