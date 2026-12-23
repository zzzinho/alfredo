package home_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
)

const testCode = "34970112332"

func TestCommissionCodes(t *testing.T) {
	tests := []struct {
		name  string
		input string
		sent  string // 빈 문자열이면 ErrInvalid
	}{
		{"숫자 11자리는 공백과 하이픈을 없앤다", " 3497-011 2332\n", testCode},
		{"숫자 21자리", "749701123365521327694", "749701123365521327694"},
		{"QR 문자열의 하이픈은 데이터라 남긴다", " MT:Y.K9042C00KA0648-00 ", "MT:Y.K9042C00KA0648-00"},
		{"숫자 10자리", "3497011233", ""},
		{"숫자가 아닌 글자", "3497011233a", ""},
		{"내용이 없는 QR", "MT:", ""},
		{"빈 코드", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, ctrl := connected(t)
				var sent string
				ctrl.commission = func(_ context.Context, code string) (home.Node, error) {
					sent = code
					return plugNamed(5, "P"), nil
				}
				_, err := s.Commission(tt.input)
				synctest.Wait()
				if tt.sent == "" && !errors.Is(err, home.ErrInvalid) || tt.sent != "" && err != nil {
					t.Errorf("err=%v", err)
				}
				if sent != tt.sent {
					t.Errorf("컨트롤러가 받은 코드 %q, want %q", sent, tt.sent)
				}
			})
		})
	}
}

func TestCommissionSucceeds(t *testing.T) {
	tests := []struct {
		name  string
		early func(home.Handler) // 결과보다 먼저 온 이벤트
		temp  float64
	}{
		{"이벤트가 없어도 기기가 목록에 있다", func(home.Handler) {}, 21.5},
		{"먼저 온 새 값을 결과가 되돌리지 않는다", func(h home.Handler) {
			h.NodeChanged(fixtureNode(t, sensor))
			h.AttributeChanged(sensor, "2/1026/0", []byte("2300"))
		}, 23},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, ctrl := connected(t)
				ctrl.commission = func(context.Context, string) (home.Node, error) {
					time.Sleep(time.Minute)
					tt.early(ctrl.handler)
					return fixtureNode(t, sensor), nil
				}
				_, events, cancel := s.Subscribe()
				defer cancel()
				begin := time.Now()
				c, err := s.Commission(testCode)
				if err != nil {
					t.Fatal(err)
				}
				if c.Status != home.CommissionRunning || c.ID == "" || c.Message == "" || !c.StartedAt.Equal(begin) || time.Since(begin) != 0 {
					t.Errorf("시작 응답 %+v", c)
				}
				time.Sleep(time.Minute)
				synctest.Wait()
				snap := s.Snapshot()
				done := snap.Commissions[0]
				want := []home.DeviceID{"4-1", "4-2", "4-3"}
				if done.ID != c.ID || done.Status != home.CommissionSucceeded || !slices.Equal(done.DeviceIDs, want) || len(snap.Devices) != 3 {
					t.Errorf("끝난 작업 %+v, 기기 %d개", done, len(snap.Devices))
				}
				if d, _ := s.Find("4-2"); d.State.Temperature == nil || *d.State.Temperature != tt.temp {
					t.Errorf("온도 %s, want %v", toJSON(t, d.State), tt.temp)
				}
				got := drain(events)
				if got[0] != "등록 running" || got[len(got)-1] != "등록 succeeded" {
					t.Errorf("이벤트 %q", got)
				}
			})
		})
	}
}

func TestCommissionFailureTellsWhatToDo(t *testing.T) {
	fail := func(r home.CommissionReason) error { return &home.CommissionError{Reason: r, Detail: "x"} }
	tests := []struct {
		name string
		err  error
		want string // 사용자가 할 일을 알려 주는 말
	}{
		{"틀린 코드", fail(home.ReasonInvalidCode), "다시 확인해 입력"},
		{"찾지 못함", fail(home.ReasonNotDiscovered), "같은 네트워크"},
		{"다른 기기의 코드", fail(home.ReasonWrongPasscode), "적힌 코드인지 확인"},
		{"시간 초과", fail(home.ReasonTimeout), "껐다 켜고"},
		{"인증서 거부", fail(home.ReasonAttestation), "정식 인증"},
		{"그 밖의 이유", fail(home.ReasonOther), "등록 대기 상태로 되돌린"},
		{"모르는 이유", fail("brand-new"), "등록 대기 상태로 되돌린"},
		{"컨트롤러 끊김", fmt.Errorf("ws: %w", home.ErrControllerDown), "다시 연결된 뒤"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, ctrl := connected(t)
				ctrl.commission = func(context.Context, string) (home.Node, error) { return home.Node{}, tt.err }
				if _, err := s.Commission(testCode); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				c := s.Snapshot().Commissions[0]
				if c.Status != home.CommissionFailed || !strings.Contains(c.Message, tt.want) {
					t.Errorf("%s: %q 에 %q 가 없다", c.Status, c.Message, tt.want)
				}
			})
		})
	}
}

func TestCommissionStopsAfterTimeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, ctrl := connected(t)
		ctrl.commission = func(ctx context.Context, _ string) (home.Node, error) {
			<-ctx.Done()
			return home.Node{}, ctx.Err()
		}
		if _, err := s.Commission(testCode); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3*time.Minute + 29*time.Second)
		if _, err := s.Commission(testCode); !errors.Is(err, home.ErrInvalid) {
			t.Errorf("도는 중에 또 시작했다: %v", err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		all := s.Snapshot().Commissions
		if len(all) != 1 || all[0].Status != home.CommissionFailed || !strings.Contains(all[0].Message, "제시간에") {
			t.Errorf("작업 %+v", all)
		}
		if _, err := s.Commission(testCode); err != nil {
			t.Errorf("끝난 뒤에도 시작할 수 없다: %v", err)
		}
		time.Sleep(4 * time.Minute)
	})
}

func TestCommissionNeedsController(t *testing.T) {
	s, _ := newService(t, filepath.Join(t.TempDir(), "labels.json"))
	if _, err := s.Commission(testCode); !errors.Is(err, home.ErrControllerDown) {
		t.Errorf("err=%v", err)
	}
}

func TestCommissionHistoryKeepsLastTen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, ctrl := connected(t)
		ctrl.commission = func(context.Context, string) (home.Node, error) { return home.Node{}, errors.New("x") }
		var ids []string
		for range 12 {
			c, err := s.Commission(testCode)
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, c.ID)
			synctest.Wait()
		}
		var got []string
		for _, c := range s.Snapshot().Commissions {
			got = append(got, c.ID)
		}
		if !slices.Equal(got, ids[2:]) {
			t.Errorf("got %v, want %v", got, ids[2:])
		}
	})
}

func TestPairingCodeNeverLeaks(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(before)
	synctest.Test(t, func(t *testing.T) {
		s, ctrl := connected(t)
		tried := make(chan struct{})
		ctrl.commission = func(_ context.Context, code string) (home.Node, error) {
			<-tried
			return home.Node{}, fmt.Errorf("commission %s: 실패", code)
		}
		_, invalid := s.Commission(testCode + "9")
		c, err := s.Commission(testCode)
		if err != nil {
			t.Fatal(err)
		}
		_, busy := s.Commission(testCode)
		close(tried)
		synctest.Wait()
		if invalid == nil || busy == nil || log.Len() == 0 {
			t.Fatalf("확인할 것이 없다: %v, %v, 로그 %d바이트", invalid, busy, log.Len())
		}
		for where, text := range map[string]string{
			"로그": log.String(), "형식 오류": invalid.Error(), "중복 오류": busy.Error(),
			"응답": toJSON(t, c), "스냅샷": toJSON(t, s.Snapshot()),
		} {
			if strings.Contains(text, testCode) {
				t.Errorf("%s 에 페어링 코드가 있다: %s", where, text)
			}
		}
	})
}
