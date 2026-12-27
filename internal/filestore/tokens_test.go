package filestore_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zzzinho/alfredo/internal/filestore"
	"github.com/zzzinho/alfredo/internal/httpapi"
	"github.com/zzzinho/alfredo/internal/storetest"
)

func openTokens(t *testing.T, path string) *filestore.Tokens {
	t.Helper()
	tokens, err := filestore.OpenTokens(path)
	if err != nil {
		t.Fatal(err)
	}
	return tokens
}

func TestTokens(t *testing.T) {
	storetest.TestTokens(t, func(t *testing.T) httpapi.Tokens {
		return openTokens(t, filepath.Join(t.TempDir(), "tokens.json"))
	})
}

func TestSessions(t *testing.T) {
	storetest.TestSessions(t, func(*testing.T) httpapi.Sessions { return filestore.NewSessions() })
}

// 저장소를 나누기 전의 버전이 쓴 파일이다.
const (
	usedToken = `    {
      "id": "NX7BU5CQMH2KQPDXJGBMBWKGJM",
      "name": "iPhone",
      "created_at": "2026-12-25T04:09:42.971629Z",
      "last_used_at": "2026-12-25T04:09:43.001175Z",
      "sha256": "d9b21522f1d1c2f39ec94be47bd64ecea4ea5733dda1201bffb7895ca1d7401c"
    }`
	unusedToken = `    {
      "id": "7MHLMFH5QGVWSHATHTQX3JOZJA",
      "name": "iPhone",
      "created_at": "2026-12-25T04:09:42.987937Z",
      "last_used_at": null,
      "sha256": "39d9fbc2e0b1727f8934509410501ad28720fbc82535b99c8708a15c3ce761d0"
    }`
	fileHead = "{\n  \"tokens\": [\n"
	fileTail = "\n  ]\n}"
)

func TestExistingTokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tokens.json")
	if err := os.WriteFile(path, []byte(fileHead+usedToken+",\n"+unusedToken+fileTail), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := openTokens(t, path).Delete(t.Context(), "7MHLMFH5QGVWSHATHTQX3JOZJA"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != fileHead+usedToken+fileTail {
		t.Errorf("하나를 지운 뒤의 파일 =\n%s", got)
	}
	tokens := openTokens(t, path)
	for raw, want := range map[string]bool{
		"kfw_jfYVNTp_rc86A8H_zXN8CLSZojUg6se1Zs3fxfM": true,
		"z4g6L3ci9J4XR3OF7C-QlfRWdyax3Ti5F_YFprcX3Zk": false, // 지운 토큰
	} {
		if token, _, ok, err := tokens.Use(t.Context(), raw); err != nil || ok != want {
			t.Errorf("%s = %+v, %v, %v", raw, token, ok, err)
		}
	}
}

func TestUnwritableTokenFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	tokens := openTokens(t, filepath.Join(dir, "tokens.json"))
	if err := tokens.Create(t.Context(), httpapi.Token{ID: "a"}, "raw-a"); err != nil {
		t.Fatal(err)
	}
	// 폴더 자리에 파일을 두면 root 로 돌려도 쓸 수 없다.
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := tokens.Create(t.Context(), httpapi.Token{ID: "b"}, "raw-b"); err == nil {
		t.Error("저장하지 못했는데 만들었다고 한다")
	}
	if _, _, err := tokens.Delete(t.Context(), "a"); err == nil {
		t.Error("저장하지 못했는데 지웠다고 한다")
	}
	for raw, want := range map[string]bool{"raw-a": true, "raw-b": false} {
		if _, _, ok, err := tokens.Use(t.Context(), raw); err != nil || ok != want {
			t.Errorf("저장에 실패한 뒤 %s = %v, %v, 원하는 값 = %v", raw, ok, err, want)
		}
	}
}
