package httpapi

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const testPublicURL = "https://alfredo-api.example.com"

func newPublicHandler(dir, publicURL string) (http.Handler, error) {
	return New(Config{
		Home:           newFakeHome(),
		Password:       testPassword,
		TokensPath:     filepath.Join(dir, "tokens.json"),
		PublicURL:      publicURL,
		SigningKeyPath: filepath.Join(dir, "signing-key.json"),
	})
}

func startPublic(t *testing.T, dir string) http.Handler {
	t.Helper()
	h, err := newPublicHandler(dir, testPublicURL)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestPublicURL(t *testing.T) {
	tests := []struct {
		name, url string
		want      string // GET /api/tokens 의 public_url. 빈 값이면 시작하지 못해야 한다
	}{
		{"https 와 호스트", "https://alfredo-api.example.com", testPublicURL},
		{"끝의 / 하나는 뗀다", "https://alfredo-api.example.com/", testPublicURL},
		{"aud 비교가 어긋나지 않게 소문자로 바꾼다", "HTTPS://Alfredo-API.example.com", testPublicURL},
		{"http 는 거부한다", "http://alfredo-api.example.com", ""},
		{"호스트만 적으면 거부한다", "alfredo-api.example.com", ""},
		{"호스트가 없으면 거부한다", "https://", ""},
		{"경로는 거부한다", "https://alfredo-api.example.com/api", ""},
		{"/ 두 개는 거부한다", "https://alfredo-api.example.com//", ""},
		{"쿼리는 거부한다", "https://alfredo-api.example.com?a=1", ""},
		{"조각은 거부한다", "https://alfredo-api.example.com#a", ""},
		{"사용자 정보는 거부한다", "https://me:hunter2@alfredo-api.example.com", ""},
		{"포트는 거부한다", "https://alfredo-api.example.com:8443", ""},
		{"끝의 줄바꿈은 거부한다", "https://alfredo-api.example.com\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			h, err := newPublicHandler(dir, tt.url)
			if tt.want == "" {
				if err == nil {
					t.Fatal("서버가 만들어졌다")
				}
				if !strings.Contains(err.Error(), "ALFREDO_PUBLIC_URL") || strings.Contains(err.Error(), "hunter2") {
					t.Errorf("오류 = %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var list struct {
				PublicURL string `json:"public_url"`
			}
			decode(t, do(h, "GET", "/api/tokens", "", login(t, h)).Body, &list)
			if list.PublicURL != tt.want {
				t.Errorf("public_url = %q, 원하는 값 = %q", list.PublicURL, tt.want)
			}
		})
	}
}

func TestWithoutPublicURLNothingChanges(t *testing.T) {
	logs := captureLogs(t)
	dir := t.TempDir()
	h, err := newPublicHandler(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	cookie := login(t, h)
	checkResponse(t, do(h, "GET", "/api/tokens", "", cookie), 200, `{"tokens":[]}`)
	_, auth := issueToken(t, h, cookie)
	if raw := strings.TrimPrefix(auth, "Authorization: Bearer "); !regexp.MustCompile(`^[\w-]{43}$`).MatchString(raw) {
		t.Errorf("토큰 = %q, 32바이트 난수가 아니다", raw)
	}
	if _, err := os.Stat(filepath.Join(dir, "signing-key.json")); !os.IsNotExist(err) {
		t.Errorf("서명 키 파일이 생겼다: %v", err)
	}
	if strings.Contains(logs.String(), "JWKS") {
		t.Errorf("공개 키를 로그에 남겼다: %s", logs)
	}
}

type jwk struct{ Kty, Crv, Alg, Use, Kid, X, Y string }

// loggedJWKS 는 운영자가 하듯 로그 한 줄에서 JWKS 를 그대로 잘라 온다.
func loggedJWKS(t *testing.T, logs string) jwk {
	t.Helper()
	_, line, ok := strings.Cut(logs, "INFO 게이트웨이에 넣을 공개 키(JWKS): ")
	line, _, _ = strings.Cut(line, "\n")
	var set struct{ Keys []jwk }
	if err := json.Unmarshal([]byte(line), &set); !ok || err != nil || len(set.Keys) != 1 {
		t.Fatalf("JWKS 한 줄이 없다: %v\n%s", err, logs)
	}
	return set.Keys[0]
}

func unbase64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSignedToken(t *testing.T) {
	logs := captureLogs(t)
	h := startPublic(t, t.TempDir())
	key := loggedJWKS(t, logs.String())
	cookie := login(t, h)
	before := time.Now().Unix()
	id, auth := issueToken(t, h, cookie)
	_, other := issueToken(t, h, cookie)

	parts := strings.Split(strings.TrimPrefix(auth, "Authorization: Bearer "), ".")
	if len(parts) != 3 {
		t.Fatalf("JWT 조각 = %d개", len(parts))
	}
	if want := `{"alg":"ES256","kid":"` + key.Kid + `","typ":"JWT"}`; string(unbase64(t, parts[0])) != want {
		t.Errorf("header = %s, 원하는 값 = %s", unbase64(t, parts[0]), want)
	}

	claims := map[string]any{}
	decode(t, strings.NewReader(string(unbase64(t, parts[1]))), &claims)
	iat, _ := claims["iat"].(float64)
	jti, _ := claims["jti"].(string)
	if int64(iat) < before || int64(iat) > time.Now().Unix() {
		t.Errorf("iat = %v", claims["iat"])
	}
	if len(unbase64(t, jti)) != 32 {
		t.Errorf("jti = %q, 256비트가 아니다", jti)
	}
	if strings.Contains(string(unbase64(t, strings.Split(other, ".")[1])), jti) {
		t.Error("두 토큰의 jti 가 같다")
	}
	delete(claims, "iat")
	delete(claims, "jti")
	if got, _ := json.Marshal(claims); string(got) != `{"aud":["alfredo-api.example.com"],"iss":"alfredo","sub":"`+id+`"}` {
		t.Errorf("나머지 claims = %s", got)
	}

	if key.Kty != "EC" || key.Crv != "P-256" || key.Alg != "ES256" || key.Use != "sig" {
		t.Errorf("JWK = %+v", key)
	}
	point := append(append([]byte{4}, unbase64(t, key.X)...), unbase64(t, key.Y)...)
	public, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
	if err != nil {
		t.Fatal(err)
	}
	signature := unbase64(t, parts[2])
	if len(signature) != 64 {
		t.Fatalf("서명 = %d바이트, 원하는 값 = 64", len(signature))
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(public, digest[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		t.Error("로그의 JWKS 로 서명을 확인할 수 없다")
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
			logs := captureLogs(t)
			dir := t.TempDir()
			path := filepath.Join(dir, "signing-key.json")
			if err := os.WriteFile(path, []byte(tt.content), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := newPublicHandler(dir, testPublicURL)
			if (err == nil) != tt.ok {
				t.Fatalf("err = %v", err)
			}
			if after, _ := os.ReadFile(path); string(after) != tt.content {
				t.Error("있던 파일을 덮어썼다")
			}
			if tt.ok {
				return
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("err = %v, 어느 파일인지 알 수 없다", err)
			}
			var secret struct{ PKCS8 string }
			json.Unmarshal([]byte(tt.content), &secret)
			for _, s := range []string{secret.PKCS8, good[10 : len(good)/2]} {
				if s != "" && strings.Contains(err.Error()+logs.String(), s) {
					t.Errorf("오류나 로그에 키가 있다: %v", err)
				}
			}
		})
	}
}

func TestPublicTokenLifecycle(t *testing.T) {
	const devices = "/api/integrations/devices"
	logs := captureLogs(t)
	dir := t.TempDir()

	private, err := newPublicHandler(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	_, old := issueToken(t, private, login(t, private))

	h := startPublic(t, dir)
	first := loggedJWKS(t, logs.String())
	keyFile, err := os.Stat(filepath.Join(dir, "signing-key.json"))
	if err != nil {
		t.Fatal(err)
	}
	if keyFile.Mode().Perm() != 0o600 {
		t.Errorf("서명 키 파일 권한 = %o", keyFile.Mode().Perm())
	}
	cookie := login(t, h)
	id, auth := issueToken(t, h, cookie)

	logs.Reset()
	h = startPublic(t, dir)
	if again := loggedJWKS(t, logs.String()); again != first {
		t.Errorf("재시작 뒤 키가 바뀌었다: %+v → %+v", first, again)
	}
	cookie = login(t, h)
	for name, header := range map[string]string{"공개 주소가 생기기 전에 만든 토큰": old, "서명한 토큰": auth} {
		if w := do(h, "GET", devices, "", header); w.Code != 200 {
			t.Errorf("%s = %d", name, w.Code)
		}
	}
	if w := do(h, "GET", devices, "", auth[:len(auth)-20]+"A"+auth[len(auth)-19:]+"x"); w.Code != 401 {
		t.Errorf("바꾼 토큰 = %d", w.Code)
	}
	do(h, "DELETE", "/api/tokens/"+id, "", cookie)
	if w := do(h, "GET", devices, "", auth); w.Code != 401 {
		t.Errorf("서명은 맞지만 지운 토큰 = %d", w.Code)
	}
}

func TestSigningSecretsStayPrivate(t *testing.T) {
	logs := captureLogs(t)
	dir := t.TempDir()
	h := startPublic(t, dir)
	cookie := login(t, h)
	w := do(h, "POST", "/api/tokens", `{"name":"iPhone"}`, cookie)
	created := w.Body.String()
	var body struct{ ID, Token string }
	decode(t, w.Body, &body)
	auth := tokenHeader + ": " + body.Token
	do(h, "POST", "/api/integrations/command", `{"device":"`+body.Token+`","action":"`+body.Token+`"}`, auth)
	do(h, "GET", "/api/integrations/state?device="+body.Token, "", auth)
	list := do(h, "GET", "/api/tokens", "", cookie).Body.String()
	do(h, "DELETE", "/api/tokens/"+body.ID, "", cookie)
	do(h, "GET", "/api/integrations/devices", "", auth)

	file, err := os.ReadFile(filepath.Join(dir, "signing-key.json"))
	if err != nil {
		t.Fatal(err)
	}
	var stored struct{ PKCS8 []byte }
	if err := json.Unmarshal(file, &stored); err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(stored.PKCS8)
	if err != nil {
		t.Fatal(err)
	}
	d, err := parsed.(*ecdsa.PrivateKey).Bytes()
	if err != nil {
		t.Fatal(err)
	}
	for name, private := range map[string]string{
		"PKCS8":     base64.StdEncoding.EncodeToString(stored.PKCS8),
		"d base64":  base64.RawURLEncoding.EncodeToString(d),
		"d decimal": new(big.Int).SetBytes(d).String(),
	} {
		if strings.Contains(logs.String()+created+list, private) {
			t.Errorf("개인 키(%s)가 로그나 응답에 있다", name)
		}
	}
	if strings.Contains(logs.String()+list, body.Token) || strings.Contains(logs.String(), body.Token[:maxLogText]) {
		t.Errorf("토큰 원문이 로그나 목록에 있다\n%s", logs)
	}
	if !strings.Contains(logs.String(), ` device=*** device_id="" action=*** `) {
		t.Errorf("조작 기록에서 토큰만 가려야 한다\n%s", logs)
	}
}
