package httpapi

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/zzzinho/alfredo/internal/jsonfile"
)

const tokenIssuer = "alfredo"

var publicURLPattern = regexp.MustCompile(`^https://([a-z0-9-]+(?:\.[a-z0-9-]+)*)/?$`)

// parsePublicURL 은 토큰의 aud 가 되는 호스트를 돌려준다. 잘못 적은 주소에 비밀번호가 있을 수 있어 오류에 값을 넣지 않는다.
func parsePublicURL(raw string) (host string, err error) {
	m := publicURLPattern.FindStringSubmatch(strings.ToLower(raw))
	if m == nil {
		return "", errors.New("ALFREDO_PUBLIC_URL 은 https://alfredo-api.example.com 처럼 https 와 호스트 이름만 적어 주세요. 포트, 경로, 쿼리, 사용자 정보는 쓸 수 없습니다")
	}
	return m[1], nil
}

// tokenSigner 는 게이트웨이가 앱보다 먼저 가짜를 거를 수 있게 토큰에 서명한다.
// 앱은 서명을 보지 않는다. 저장된 해시가 유일한 기준이라서 지운 토큰은 바로 막힌다.
type tokenSigner struct {
	host string
	key  *ecdsa.PrivateKey
	kid  string
}

func newTokenSigner(host, keyPath string) (*tokenSigner, error) {
	key, err := openSigningKey(keyPath)
	if err != nil {
		return nil, fmt.Errorf("httpapi: 서명 키: %w", err)
	}
	s := &tokenSigner{host: host, key: key}
	x, y := s.point()
	// RFC 7638 지문. 필드 순서도 규격이다.
	thumbprint := sha256.Sum256(fmt.Appendf(nil, `{"crv":"P-256","kty":"EC","x":"%s","y":"%s"}`, x, y))
	s.kid = base64.RawURLEncoding.EncodeToString(thumbprint[:])
	// 속성으로 넣으면 slog 가 따옴표를 이스케이프해 그대로 복사해 쓸 수 없다.
	slog.Info("게이트웨이에 넣을 공개 키(JWKS): " + s.jwks())
	return s, nil
}

type signingKeyFile struct {
	PKCS8 []byte `json:"pkcs8"`
}

// openSigningKey 는 파일이 없을 때만 새로 만든다. 깨진 파일을 덮어쓰면 만들어 둔 토큰이 모두 게이트웨이에서 막힌다.
func openSigningKey(path string) (*ecdsa.PrivateKey, error) {
	if path == "" {
		return nil, errors.New("파일 경로가 비어 있습니다")
	}
	var f *signingKeyFile
	if err := jsonfile.Load(path, &f); err != nil {
		return nil, err
	}
	if f != nil {
		parsed, _ := x509.ParsePKCS8PrivateKey(f.PKCS8)
		key, ok := parsed.(*ecdsa.PrivateKey)
		if !ok || key.Curve != elliptic.P256() {
			return nil, fmt.Errorf("%s 에 P-256 개인 키가 없습니다. 백업을 되돌리거나, 파일을 다른 곳으로 옮기고 새로 시작해 주세요", path)
		}
		return key, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return key, jsonfile.Save(path, signingKeyFile{der})
}

// point 는 공개 키의 좌표를 JWK 의 x, y 로 돌려준다.
func (s *tokenSigner) point() (x, y string) {
	b, err := s.key.PublicKey.Bytes() // 0x04, x 32바이트, y 32바이트
	if err != nil {
		panic(err) // P-256 키에서는 실패하지 않는다
	}
	return base64.RawURLEncoding.EncodeToString(b[1:33]), base64.RawURLEncoding.EncodeToString(b[33:])
}

func (s *tokenSigner) jwks() string {
	x, y := s.point()
	return fmt.Sprintf(`{"keys":[{"kty":"EC","crv":"P-256","alg":"ES256","use":"sig","kid":"%s","x":"%s","y":"%s"}]}`, s.kid, x, y)
}

func (s *tokenSigner) sign(id string, issuedAt time.Time) (string, error) {
	header, err := json.Marshal(map[string]string{"alg": "ES256", "typ": "JWT", "kid": s.kid})
	if err != nil {
		return "", err
	}
	claims, err := json.Marshal(map[string]any{
		"iss": tokenIssuer, "aud": []string{s.host}, "sub": id, "iat": issuedAt.Unix(), "jti": newSecret(),
	})
	if err != nil {
		return "", err
	}
	signed := base64.RawURLEncoding.EncodeToString(header) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(signed))
	r, sValue, err := ecdsa.Sign(rand.Reader, s.key, digest[:])
	if err != nil {
		return "", err
	}
	// JWS 는 ASN.1 이 아니라 32바이트씩 이어 붙인 r, s 를 쓴다.
	var signature [64]byte
	r.FillBytes(signature[:32])
	sValue.FillBytes(signature[32:])
	return signed + "." + base64.RawURLEncoding.EncodeToString(signature[:]), nil
}
