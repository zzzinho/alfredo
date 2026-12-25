package main

import (
	"cmp"
	"context"
	"crypto/ecdsa"
	"errors"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/zzzinho/alfredo/internal/filestore"
	"github.com/zzzinho/alfredo/internal/home"
	"github.com/zzzinho/alfredo/internal/httpapi"
	"github.com/zzzinho/alfredo/internal/pgstore"
)

// stores 는 앱의 상태를 두는 곳이다. 파일이나 Postgres 가운데 하나만 쓴다.
type stores struct {
	kind       string
	tokens     httpapi.Tokens
	sessions   httpapi.Sessions
	registry   home.Registry
	signingKey *ecdsa.PrivateKey // 공개 주소가 없으면 nil

	ready func() bool               // 기다릴 것이 없으면 nil
	run   func(ctx context.Context) // 서버가 요청을 마칠 때까지 돌아야 한다
}

func openStores(password string, public bool) (stores, error) {
	databaseURL, storeKey := os.Getenv("ALFREDO_DATABASE_URL"), os.Getenv("ALFREDO_STORE_KEY")
	keyFile := os.Getenv("ALFREDO_SIGNING_KEY_FILE")
	if databaseURL == "" {
		if storeKey != "" {
			// 주소를 빠뜨린 것이다. 파일로 시작하면 토큰이 하나도 없는 앱이 조용히 뜬다.
			return stores{}, errors.New("ALFREDO_STORE_KEY 는 있는데 ALFREDO_DATABASE_URL 이 비어 있습니다")
		}
		return openFiles(cmp.Or(os.Getenv("ALFREDO_DATA_DIR"), "data"), keyFile, public)
	}

	key, err := parseStoreKey(storeKey)
	if err != nil {
		return stores{}, err
	}
	pg, err := pgstore.New(pgstore.Config{URL: databaseURL, Key: key, Password: password, Log: slog.Default()})
	if err != nil {
		return stores{}, err
	}
	s := stores{kind: "postgres", tokens: pg.Tokens(), sessions: pg.Sessions(), registry: pg.Registry(), ready: pg.Ready, run: pg.Run}
	if public {
		if keyFile == "" {
			return stores{}, errors.New("Postgres 와 ALFREDO_PUBLIC_URL 을 함께 쓰려면 ALFREDO_SIGNING_KEY_FILE 에 서명 키 파일의 경로를 넣어 주세요. 파일은 `alfredo keygen signing` 으로 만듭니다")
		}
		if s.signingKey, err = filestore.ReadSigningKey(keyFile); err != nil {
			return stores{}, err
		}
	}
	return s, nil
}

func openFiles(dir, keyFile string, public bool) (s stores, err error) {
	s = stores{kind: "file", sessions: filestore.NewSessions(), run: func(context.Context) {}}
	if s.registry, err = filestore.NewRegistry(dir); err != nil {
		return stores{}, err
	}
	if s.tokens, err = filestore.OpenTokens(filepath.Join(dir, "tokens.json")); err != nil {
		return stores{}, err
	}
	switch {
	case !public:
	case keyFile != "":
		s.signingKey, err = filestore.ReadSigningKey(keyFile)
	default:
		s.signingKey, err = filestore.OpenSigningKey(filepath.Join(dir, "signing-key.json"))
	}
	return s, err
}
