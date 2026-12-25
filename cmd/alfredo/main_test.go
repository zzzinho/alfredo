package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// pipeListener 는 synctest 의 가짜 시간으로 실제 http.Server 를 돌리려고 쓴다.
type pipeListener struct{ conns chan net.Conn }

func (l pipeListener) Accept() (net.Conn, error) {
	c, ok := <-l.conns
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}
func (l pipeListener) Close() error   { close(l.conns); return nil }
func (l pipeListener) Addr() net.Addr { return &net.TCPAddr{} }

func TestServerLimits(t *testing.T) {
	tests := []struct {
		name      string
		cookie    int           // 바이트
		readAfter time.Duration // 응답을 이만큼 뒤에 읽는다
		want      string        // 받은 상태 줄. 비우면 응답 없이 끊겨 있어야 한다
	}{
		{"다른 서비스의 큰 쿠키가 함께 와도 받는다", 30 << 10, 0, "HTTP/1.1 200 OK"},
		{"헤더가 40KB 면 거부한다", 40 << 10, 0, "HTTP/1.1 431 Request Header Fields Too Large"},
		{"응답을 59초 뒤에 읽어도 받는다", 0, 59 * time.Second, "HTTP/1.1 200 OK"},
		{"응답을 1분 넘게 읽지 않으면 끊는다", 0, 61 * time.Second, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := pipeListener{make(chan net.Conn, 1)}
				srv := newServer(t.Context(), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") }))
				go srv.Serve(l)
				client, conn := net.Pipe()
				l.conns <- conn
				defer func() { client.Close(); srv.Close() }()

				go fmt.Fprintf(client, "GET / HTTP/1.1\r\nHost: a\r\nConnection: close\r\nCookie: %s\r\n\r\n", strings.Repeat("a", tt.cookie))
				time.Sleep(tt.readAfter)
				reply, err := io.ReadAll(client) // 서버가 연결을 닫아야 끝난다
				if err != nil {
					t.Fatal(err)
				}
				if got, _, _ := strings.Cut(string(reply), "\r\n"); got != tt.want {
					t.Errorf("상태 줄 = %q, 원하는 값 = %q", got, tt.want)
				}
			})
		})
	}
}

func TestSigningKeyIsMadeOnlyForPublicURL(t *testing.T) {
	tests := []struct {
		name, publicURL string
		made            bool
	}{
		{"공개 주소가 없으면 만들지 않는다", "", false},
		{"공개 주소가 있으면 데이터 폴더에 만든다", "https://alfredo-api.example.com", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("ALFREDO_ADDR", "127.0.0.1:0")
			t.Setenv("ALFREDO_MATTER_URL", "ws://127.0.0.1:1/ws")
			t.Setenv("ALFREDO_DATA_DIR", dir)
			t.Setenv("ALFREDO_PASSWORD", "test")
			t.Setenv("ALFREDO_PUBLIC_URL", tt.publicURL)
			ctx, cancel := context.WithCancel(t.Context())
			cancel() // 시작하자마자 끝낸다
			if err := run(ctx); err != nil {
				t.Fatal(err)
			}
			_, err := os.Stat(filepath.Join(dir, "signing-key.json"))
			if made := err == nil; made != tt.made {
				t.Errorf("서명 키 파일이 있음 = %v, 원하는 값 = %v", made, tt.made)
			}
		})
	}
}
