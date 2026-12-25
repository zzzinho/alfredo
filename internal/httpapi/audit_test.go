package httpapi_test

import (
	"bytes"
	"context"
	"log"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
	"github.com/zzzinho/alfredo/internal/httpapi"
)

// captureLogs 는 서버가 쓰는 기본 slog 형식 그대로, 시각만 빼고 모은다.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	flags, out := log.Flags(), log.Writer()
	log.SetFlags(0)
	log.SetOutput(&logs)
	t.Cleanup(func() {
		log.SetFlags(flags)
		log.SetOutput(out)
	})
	return &logs
}

func checkLogs(t *testing.T, logs *bytes.Buffer, want ...string) {
	t.Helper()
	got := strings.Split(strings.TrimSuffix(logs.String(), "\n"), "\n")
	if !slices.Equal(got, want) {
		t.Errorf("로그 =\n%s\n원하는 값 =\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAuditLog(t *testing.T) {
	const command = "/api/integrations/command"
	tests := []struct {
		name, method, target, body string
		header                     string // 비우면 세션과 토큰을 모두 보낸다
		want                       string // {id} 는 토큰 ID
	}{
		{"조작", "POST", command, `{"device":"1-1","action":"set_brightness","value":"40"}`, "",
			`INFO 외부 도구 조작 token=iPhone token_id={id} device="거실 조명" device_id=1-1 action=set_brightness value=40 status=200 peer=192.0.2.1`},
		{"모르는 기기의 조작은 요청에 적힌 이름을 남긴다", "POST", command, `{"device":"다락","action":"켜기"}`, "",
			`INFO 외부 도구 조작 token=iPhone token_id={id} device=다락 device_id="" action=on status=404 peer=192.0.2.1`},
		{"조회", "GET", "/api/integrations/devices", "", "",
			`INFO 외부 도구 조회 token=iPhone token_id={id} route="GET /api/integrations/devices" status=200 peer=192.0.2.1`},
		{"실패한 조회", "GET", "/api/integrations/state?device=9-9", "", "",
			`INFO 외부 도구 조회 token=iPhone token_id={id} route="GET /api/integrations/state" status=404 peer=192.0.2.1`},
		{"토큰 없는 요청", "POST", command, "", "Accept: */*",
			`WARN 외부 도구 인증 실패 route="POST /api/integrations/command" reason="토큰 없음" peer=192.0.2.1`},
		{"틀린 토큰", "POST", command, "", "Authorization: Bearer guess",
			`WARN 외부 도구 인증 실패 route="POST /api/integrations/command" reason="토큰 틀림" peer=192.0.2.1`},
		{"X-Alfredo-Token 의 틀린 토큰", "POST", command, "", "X-Alfredo-Token: guess",
			`WARN 외부 도구 인증 실패 route="POST /api/integrations/command" reason="토큰 틀림" peer=192.0.2.1`},
		{"로그인", "POST", "/api/login", `{"password":"` + testPassword + `"}`, "",
			`INFO 웹 로그인 성공 peer=192.0.2.1`},
		{"틀린 비밀번호", "POST", "/api/login", `{"password":"guess"}`, "",
			`WARN 웹 로그인 실패 reason="비밀번호 틀림" peer=192.0.2.1`},
		{"토큰 지우기", "DELETE", "/api/tokens/{id}", "", "",
			`INFO 연결 토큰 지우기 token=iPhone token_id={id} peer=192.0.2.1`},
		{"기기 등록", "POST", "/api/commissions", `{"code":"34970112332"}`, "",
			`INFO 기기 등록 시작 commission=c1 peer=192.0.2.1`},
		{"기기 삭제", "DELETE", "/api/nodes/1", "", "",
			`INFO 기기 삭제 devices="거실 조명" node=1 peer=192.0.2.1`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			h := newHandler(t, newFakeHome())
			cookie := login(t, h)
			id, auth := issueToken(t, h, cookie)
			if made := "INFO 연결 토큰 만들기 token=iPhone token_id=" + id + " peer=192.0.2.1\n"; !strings.HasSuffix(logs.String(), made) {
				t.Errorf("토큰을 만든 기록이 없다: %s", logs)
			}
			logs.Reset()
			headers := []string{cookie, auth}
			if tt.header != "" {
				headers = []string{tt.header}
			}
			do(h, tt.method, strings.ReplaceAll(tt.target, "{id}", id), tt.body, headers...)
			checkLogs(t, logs, strings.ReplaceAll(tt.want, "{id}", id))
		})
	}
}

func TestAuditLogEscapesUserText(t *testing.T) {
	tests := []struct{ name, device, want string }{
		{"줄바꿈으로 새 줄을 만들지 못한다", `x\n2026/01/01 00:00:00 INFO 웹 로그인 성공`, `"x\n2026/01/01 00:00:00 INFO 웹 로그인 성공"`},
		{"빈칸과 등호로 다른 필드를 흉내 내지 못한다", `x status=200`, `"x status=200"`},
		{"터미널 제어 문자와 글자 방향을 바꾸는 문자", `\u001b[2J\u202e`, `"\x1b[2J\u202e"`},
		{"긴 이름은 100자에서 자른다", strings.Repeat("가", 60_000/3), strings.Repeat("가", 100) + "…"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			h := newHandler(t, newFakeHome())
			id, auth := issueToken(t, h, login(t, h))
			logs.Reset()
			do(h, "POST", "/api/integrations/command", `{"device":"`+tt.device+`","action":"on"}`, auth)
			checkLogs(t, logs, `INFO 외부 도구 조작 token=iPhone token_id=`+id+` device=`+tt.want+` device_id="" action=on status=404 peer=192.0.2.1`)
		})
	}
}

func TestAuditLogForwardedAddress(t *testing.T) {
	tests := []struct{ name, header, want string }{
		{"프록시가 뒤에 덧붙인 주소 셋까지만 쓴다", "1.1.1.1, 2.2.2.2, 203.0.113.9, 10.0.0.1", " forwarded_for_unverified=2.2.2.2,203.0.113.9,10.0.0.1"},
		{"주소가 하나면 그것만 쓴다", "203.0.113.9", " forwarded_for_unverified=203.0.113.9"},
		{"주소가 아닌 값은 버린다", "secret", ""},
		{"주소 뒤에 붙인 글은 버린다", "fe80::1%secret", " forwarded_for_unverified=fe80::1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			do(newHandler(t, newFakeHome()), "POST", "/api/login", `{"password":"`+testPassword+`"}`, "X-Forwarded-For: "+tt.header)
			checkLogs(t, logs, "INFO 웹 로그인 성공 peer=192.0.2.1"+tt.want)
		})
	}
}

func TestAuditLogGroupsRepeats(t *testing.T) {
	const (
		failed = `외부 도구 인증 실패 %route="GET /api/integrations/devices" reason="토큰 틀림" peer=192.0.2.1`
		read   = `외부 도구 조회 %token=iPhone token_id={id} route="GET /api/integrations/devices" status=200 peer=192.0.2.1`
	)
	line := func(level, text, repeated string) string {
		return level + " " + strings.Replace(text, "%", repeated, 1)
	}
	tests := []struct {
		name   string
		auth   string        // 비우면 올바른 토큰
		every  time.Duration // 묶음마다 이만큼 기다린다
		bursts []int
		want   []string
	}{
		{"인증 실패 1만 번은 첫 줄과 횟수 한 줄이다", "Authorization: Bearer guess", time.Minute, []int{10_000},
			[]string{line("WARN", failed, ""), line("WARN", failed, "repeated=9999 within=1m0s ")}},
		{"이어지는 실패는 1분에 한 줄이다", "Authorization: Bearer guess", time.Minute, []int{2, 500},
			[]string{line("WARN", failed, ""), line("WARN", failed, "repeated=1 within=1m0s "), line("WARN", failed, "repeated=500 within=1m0s ")}},
		{"조용해진 뒤의 실패는 다시 바로 남긴다", "Authorization: Bearer guess", time.Minute, []int{1, 1},
			[]string{line("WARN", failed, ""), line("WARN", failed, "")}},
		{"조회는 1시간마다 묶는다", "", time.Hour, []int{60},
			[]string{line("INFO", read, ""), line("INFO", read, "repeated=59 within=1h0m0s ")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				logs := captureLogs(t)
				h := newHandler(t, newFakeHome())
				id, auth := issueToken(t, h, login(t, h))
				if tt.auth != "" {
					auth = tt.auth
				}
				logs.Reset()
				for _, n := range tt.bursts {
					for range n {
						do(h, "GET", "/api/integrations/devices", "", auth)
					}
					time.Sleep(tt.every)
					synctest.Wait()
				}
				var want []string
				for _, w := range tt.want {
					want = append(want, strings.ReplaceAll(w, "{id}", id))
				}
				checkLogs(t, logs, want...)
			})
		})
	}
}

func TestLoginFloodStaysShortInLogs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := captureLogs(t)
		h := newHandler(t, newFakeHome())
		for range 10_000 {
			do(h, "POST", "/api/login", `{"password":"guess"}`)
		}
		time.Sleep(httpapi.FailureEvery)
		synctest.Wait()
		lines := strings.Split(strings.TrimSuffix(logs.String(), "\n"), "\n")
		slices.Sort(lines) // 같은 순간에 울리는 두 타이머의 순서는 정해져 있지 않다
		want := []string{
			`WARN 웹 로그인 실패 reason="비밀번호 틀림" peer=192.0.2.1`,
			`WARN 웹 로그인 실패 reason="실패가 이어져 확인하지 않음" peer=192.0.2.1`,
			`WARN 웹 로그인 실패 repeated=4 within=1m0s reason="비밀번호 틀림" peer=192.0.2.1`,
			`WARN 웹 로그인 실패 repeated=9994 within=1m0s reason="실패가 이어져 확인하지 않음" peer=192.0.2.1`,
		}
		if !slices.Equal(lines, want) {
			t.Errorf("로그 =\n%s", strings.Join(lines, "\n"))
		}
	})
}

// go test -race 로 돌려야 경쟁까지 확인한다.
func TestAuditLogCountsConcurrentRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const workers, each = 8, 100
		logs := captureLogs(t)
		fake := newFakeHome()
		fake.execute = func(context.Context) error { return home.ErrOffline }
		h := newHandler(t, fake)
		_, auth := issueToken(t, h, login(t, h))
		logs.Reset()
		var wg sync.WaitGroup
		for range workers {
			wg.Go(func() {
				for range each {
					time.Sleep(2 * workers * httpapi.RequestEvery) // 요청 제한에 걸리지 않게 쉰다
					do(h, "GET", "/api/integrations/devices", "", "Authorization: Bearer guess")
					do(h, "GET", "/api/integrations/devices", "", auth)
					do(h, "POST", "/api/integrations/command", `{"device":"1-1","action":"on"}`, auth)
				}
			})
		}
		wg.Wait()
		time.Sleep(httpapi.ReadEvery)
		synctest.Wait()

		count := func(message string) int {
			total := 0
			for line := range strings.Lines(logs.String()) {
				if !strings.Contains(line, message) {
					continue
				}
				n := 1
				if m := regexp.MustCompile(`repeated=(\d+)`).FindStringSubmatch(line); m != nil {
					n, _ = strconv.Atoi(m[1])
				}
				total += n
			}
			return total
		}
		for _, message := range []string{"외부 도구 인증 실패", "외부 도구 조회", "외부 도구 조작"} {
			if got := count(message); got != workers*each {
				t.Errorf("%s = %d번, 원하는 값 = %d번", message, got, workers*each)
			}
		}
	})
}
