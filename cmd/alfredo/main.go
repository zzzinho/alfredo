// alfredo 는 Matter 기기를 웹 UI 와 외부 도구로 조작하는 홈 서버다.
package main

import (
	"cmp"
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/zzzinho/alfredo/internal/filestore"
	"github.com/zzzinho/alfredo/internal/home"
	"github.com/zzzinho/alfredo/internal/httpapi"
	"github.com/zzzinho/alfredo/internal/matterjs"
	"github.com/zzzinho/alfredo/web"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var err error
	if len(os.Args) > 1 {
		err = command(os.Stdout, os.Args[1:])
	} else {
		err = run(ctx)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "alfredo:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	addr := cmp.Or(os.Getenv("ALFREDO_ADDR"), "127.0.0.1:8090")
	matterURL := cmp.Or(os.Getenv("ALFREDO_MATTER_URL"), "ws://127.0.0.1:5580/ws")
	dataDir := cmp.Or(os.Getenv("ALFREDO_DATA_DIR"), "data")
	password := os.Getenv("ALFREDO_PASSWORD")
	if password == "" {
		return errors.New("ALFREDO_PASSWORD 에 웹 UI 비밀번호를 넣어 주세요")
	}

	ctrl, err := matterjs.New(matterURL, slog.Default())
	if err != nil {
		return err
	}
	svc, err := home.NewService(ctrl, filepath.Join(dataDir, "labels.json"), filepath.Join(dataDir, "pairings.json"))
	if err != nil {
		return err
	}
	tokens, err := filestore.OpenTokens(filepath.Join(dataDir, "tokens.json"))
	if err != nil {
		return err
	}
	publicURL := os.Getenv("ALFREDO_PUBLIC_URL")
	var signingKey *ecdsa.PrivateKey
	if publicURL != "" {
		if signingKey, err = filestore.OpenSigningKey(filepath.Join(dataDir, "signing-key.json")); err != nil {
			return err
		}
	}
	handler, err := httpapi.New(httpapi.Config{
		Home:         svc,
		Static:       web.Static(),
		Password:     password,
		Tokens:       tokens,
		Sessions:     filestore.NewSessions(),
		SecureCookie: os.Getenv("ALFREDO_SECURE_COOKIE") == "true",

		PublicURL:  publicURL,
		SigningKey: signingKey,
	})
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	srv := newServer(ctx, handler)
	done := make(chan error, 2)
	go func() { done <- svc.Run(ctx) }()
	go func() { done <- srv.Serve(ln) }()
	slog.Info("Alfredo 를 시작했습니다", "url", "http://"+ln.Addr().String(), "matter", matterURL)

	first := <-done
	cancel()
	shutdownCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	srv.Shutdown(shutdownCtx)
	<-done
	if errors.Is(first, context.Canceled) {
		return nil
	}
	return first
}

func newServer(ctx context.Context, handler http.Handler) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		// 응답을 읽지 않는 연결을 끊는다. 가장 오래 걸리는 기기 삭제(본문 버리기까지 40초)보다 길어야 한다. SSE 는 스스로 늘린다.
		WriteTimeout: time.Minute,
		IdleTimeout:  2 * time.Minute,
		// 기본값 1MB 는 연결 몇백 개로 메모리를 다 쓴다. 상위 도메인의 큰 쿠키가 함께 올 수 있어 더 줄이지 않는다.
		MaxHeaderBytes: 32 << 10,
		// 열린 SSE 는 Shutdown 만으로 끝나지 않는다. 요청 ctx 가 함께 취소돼야 한다.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
}
