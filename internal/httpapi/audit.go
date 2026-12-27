package httpapi

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/zzzinho/alfredo/internal/home"
)

const (
	maxLogText   = 100
	maxForwarded = 3
	failureEvery = time.Minute
	readEvery    = time.Hour
)

// logText 는 사용자가 넣은 글의 길이를 줄인다. 줄바꿈과 제어 문자는 slog 가 속성 값에서 이스케이프한다.
func logText(s string) string {
	if utf8.RuneCountInString(s) <= maxLogText {
		return s
	}
	return string([]rune(s)[:maxLogText]) + "…"
}

// from 은 요청이 온 곳이다. 프록시 뒤에서는 peer 가 프록시 주소라서 X-Forwarded-For 도 남긴다.
// 이 헤더는 누구나 지어낼 수 있고 프록시는 뒤에 덧붙인다. 그래서 뒤에서부터 maxForwarded 개만, 주소일 때만 쓴다.
func from(r *http.Request) []any {
	attrs := []any{"peer", clientKey(r)}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	var addrs []string
	for _, hop := range hops[max(0, len(hops)-maxForwarded):] {
		if addr, err := netip.ParseAddr(strings.TrimSpace(hop)); err == nil {
			addrs = append(addrs, addr.WithZone("").String())
		}
	}
	if len(addrs) > 0 {
		attrs = append(attrs, "forwarded_for_unverified", strings.Join(addrs, ","))
	}
	return attrs
}

func logEvent(r *http.Request, message string, attrs ...any) {
	slog.Info(message, append(attrs, from(r)...)...)
}

// repeatLog 는 같은 일의 첫 번째를 바로 남기고, 이어지는 것은 every 마다 횟수로 묶는다.
// attrs 가 같으면 같은 일이다. 메모리와 로그가 넘치지 않도록 요청이 마음대로 정하는 값은 attrs 에 넣지 않는다.
type repeatLog struct {
	level   slog.Level
	message string
	every   time.Duration

	mu   sync.Mutex
	seen map[string]*repeated
}

type repeated struct {
	count int   // 마지막으로 남긴 뒤의 횟수
	last  []any // 마지막 요청의 detail
}

func newRepeatLog(level slog.Level, message string, every time.Duration) *repeatLog {
	return &repeatLog{level: level, message: message, every: every, seen: map[string]*repeated{}}
}

func (l *repeatLog) add(r *http.Request, attrs ...any) {
	l.addDetail(from(r), attrs...)
}

// addDetail 의 detail 은 매번 달라도 되는 값이다. 묶는 기준에 넣지 않고, 묶음마다 처음과 마지막 것만 남긴다.
func (l *repeatLog) addDetail(detail []any, attrs ...any) {
	key := fmt.Sprintf("%#v", attrs)
	l.mu.Lock()
	defer l.mu.Unlock()
	if e, ok := l.seen[key]; ok {
		e.count++
		e.last = detail
		return
	}
	l.seen[key] = &repeated{}
	slog.Log(context.Background(), l.level, l.message, append(attrs, detail...)...)
	time.AfterFunc(l.every, func() { l.flush(key, attrs) })
}

func (l *repeatLog) flush(key string, attrs []any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.seen[key]
	if e.count == 0 {
		delete(l.seen, key)
		return
	}
	summary := append([]any{"repeated", e.count, "within", l.every}, attrs...)
	slog.Log(context.Background(), l.level, l.message, append(summary, e.last...)...)
	*e = repeated{}
	time.AfterFunc(l.every, func() { l.flush(key, attrs) })
}

type tokenKey struct{}

func withToken(r *http.Request, t Token) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), tokenKey{}, t))
}

// requestTokenInfo 는 tokenOnly 경로에서만 부른다.
func requestTokenInfo(r *http.Request) Token {
	return r.Context().Value(tokenKey{}).(Token)
}

func tokenAttrs(r *http.Request) []any {
	t := requestTokenInfo(r)
	return []any{"token", logText(t.Name), "token_id", t.ID}
}

func statusOf(err error) int {
	if err == nil {
		return http.StatusOK
	}
	status, _ := describeError(err)
	return status
}

// logRead 는 상태를 자주 조회하는 도구가 로그를 채우지 않게 묶어서 남긴다.
func (s *server) logRead(next func(http.ResponseWriter, *http.Request) error) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		err := next(w, r)
		s.reads.add(r, append(tokenAttrs(r), "route", r.Pattern, "status", statusOf(err))...)
		return err
	}
}

// logCommand 의 d 는 기기를 찾지 못했으면 빈 값이다. 그때는 요청에 적힌 이름을 남긴다.
func logCommand(r *http.Request, d home.Device, requested string, cmd home.Command, err error) {
	// 도구의 입력 칸을 헷갈려 토큰을 기기나 동작에 넣었을 수 있다.
	hideToken := func(s string) string { return logText(strings.ReplaceAll(s, requestToken(r), "***")) }
	attrs := append(tokenAttrs(r),
		"device", hideToken(cmp.Or(d.Name, requested)), "device_id", d.ID, "action", hideToken(string(cmd.Action)))
	if cmd.Value != nil {
		attrs = append(attrs, "value", *cmd.Value)
	}
	logEvent(r, "외부 도구 조작", append(attrs, "status", statusOf(err))...)
}
