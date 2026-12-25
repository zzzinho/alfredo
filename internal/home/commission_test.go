package home_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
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
				if d, _ := s.Find(t.Context(), "4-2"); d.State.Temperature == nil || *d.State.Temperature != tt.temp {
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
		{"시간 초과", fail(home.ReasonTimeout), "등록 대기 상태가 아닌"},
		{"인증서 거부", fail(home.ReasonAttestation), "정식 인증"},
		{"그 밖의 이유", fail(home.ReasonOther), "등록 대기 상태로 되돌린"},
		{"모르는 이유", fail("brand-new"), "등록 대기 상태로 되돌린"},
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

// 컨트롤러는 답을 주지 못해도 등록을 계속한다. 바로 실패로 끝내고 다시 시도하면 등록 두 개가 함께 돈다.
func TestCommissionWithoutAnswerKeepsItsPlace(t *testing.T) {
	tests := []struct {
		name string
		do   func(ctx context.Context) error
	}{
		{"연결이 끊겼다", func(context.Context) error { return fmt.Errorf("ws: %w", home.ErrControllerDown) }},
		{"3분 30초 안에 답이 없다", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			s, ctrl := settled(t)
			ctrl.commission = func(ctx context.Context, _ string) (home.Node, error) { return home.Node{}, tt.do(ctx) }
			if _, err := s.Commission(testCode); err != nil {
				t.Fatal(err)
			}
			time.Sleep(3*time.Minute + 59*time.Second)
			if got := s.Snapshot().Commissions[0].Status; got != home.CommissionRunning {
				t.Errorf("4분이 되기 전의 상태 %s", got)
			}
			if _, err := s.Commission(testCode); !errors.Is(err, home.ErrInvalid) {
				t.Errorf("4분이 되기 전에 또 시작했다: %v", err)
			}
			time.Sleep(time.Second)
			synctest.Wait()
			all := s.Snapshot().Commissions
			if len(all) != 1 || all[0].Status != home.CommissionFailed || all[0].Message != home.CommissionLost {
				t.Errorf("4분이 지난 작업 %+v", all)
			}
			if _, err := s.Commission(testCode); err != nil {
				t.Errorf("4분이 지나도 시작할 수 없다: %v", err)
			}
			time.Sleep(4 * time.Minute)
		})
	}
}

// 시작하지 않은 등록은 자리를 남기지 않는다.
func TestRefusedCommissionFreesItsPlace(t *testing.T) {
	tests := []struct {
		name  string
		spoil func(*fakeController)
	}{
		{"컨트롤러가 끊겼다", func(c *fakeController) { c.handler.Disconnected(errors.New("EOF")) }},
		{"코드가 틀렸다", func(c *fakeController) {
			c.parse = func(context.Context) (home.PairingCode, error) {
				return home.PairingCode{}, &home.CommissionError{Reason: home.ReasonInvalidCode}
			}
		}},
		{"확인하는 동안 끊겼다", func(c *fakeController) {
			c.parse = func(context.Context) (home.PairingCode, error) {
				c.handler.Disconnected(errors.New("EOF"))
				return testPairing, nil
			}
		}},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			s, ctrl := settled(t)
			tt.spoil(ctrl)
			if _, err := s.Commission(testCode); err == nil {
				t.Fatal("거부하지 않았다")
			}
			ctrl.parse = nil
			ctrl.handler.Connected(testInfo, nil)
			ctrl.commission = func(context.Context, string) (home.Node, error) { return plugNamed(5, "P"), nil }
			if _, err := s.Commission(testCode); err != nil {
				t.Errorf("바로 다시 시작할 수 없다: %v", err)
			}
		})
	}
}

func TestCommissionWaitsForController(t *testing.T) {
	tests := []struct {
		name  string
		after time.Duration // 다시 접속되기까지. 0 이면 끝까지 안 된다
		took  time.Duration
		want  error
	}{
		{"다시 접속하면 등록을 이어 간다", 4 * time.Second, 4 * time.Second, nil},
		{"9초 안에 접속하지 못하면 포기한다", 0, 9 * time.Second, home.ErrControllerDown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, ctrl := newService(t, t.TempDir())
				ctrl.commission = func(context.Context, string) (home.Node, error) { return plugNamed(5, "P"), nil }
				begin := time.Now()
				ctrl.reconnect = func() {
					if tt.after > 0 && time.Since(begin) >= tt.after-500*time.Millisecond {
						ctrl.handler.Connected(testInfo, nil)
					}
				}
				if _, err := s.Commission(testCode); !errors.Is(err, tt.want) {
					t.Errorf("err=%v, want %v", err, tt.want)
				}
				if took := time.Since(begin); took != tt.took {
					t.Errorf("%v 걸렸다, want %v", took, tt.took)
				}
				synctest.Wait()
				if got := len(s.Snapshot().Devices); (got == 1) != (tt.want == nil) {
					t.Errorf("기기 %d개", got)
				}
			})
		})
	}
}

// slowStore 는 저장소를 기다리는 한도(1.5초)를 거의 다 쓰고 답한다.
type slowStore struct{ home.Registry }

func (s slowStore) ReserveCommission(ctx context.Context, id string, lease time.Duration) error {
	time.Sleep(1499 * time.Millisecond)
	return s.Registry.ReserveCommission(ctx, id, lease)
}

func (s slowStore) SaveCommission(ctx context.Context, c home.Commission) error {
	time.Sleep(1499 * time.Millisecond)
	return s.Registry.SaveCommission(ctx, c)
}

// 웹 UI 는 20초 뒤에 포기한다. 그 뒤에 시작한 등록은 사용자가 실패한 것으로 안다.
func TestCommissionAnswersBeforeWebGivesUp(t *testing.T) {
	const web, loginCheck = 20 * time.Second, 1500 * time.Millisecond
	for _, after := range []time.Duration{8 * time.Second, 9 * time.Second, 10 * time.Second, 11 * time.Second} {
		bubble(t, fmt.Sprintf("컨트롤러가 %v 뒤에 돌아오고 모든 단계가 느리다", after), func(t *testing.T) {
			s, ctrl := launch(t, slowStore{newOutage(t)})
			ctrl.parse = func(ctx context.Context) (home.PairingCode, error) {
				<-ctx.Done()
				return home.PairingCode{}, ctx.Err()
			}
			ctrl.commission = func(context.Context, string) (home.Node, error) { return plugNamed(5, "P"), nil }
			begin := time.Now()
			time.AfterFunc(after, func() { ctrl.handler.Connected(testInfo, nil) })
			_, err := s.Commission(testCode)
			if took := time.Since(begin); took >= web-loginCheck {
				t.Errorf("%v 걸렸다, err=%v", took, err)
			}
			time.Sleep(time.Minute)
		})
	}
}

func TestCommissionChecksCodeFirst(t *testing.T) {
	tests := []struct {
		name    string
		parse   func(context.Context) error
		refused string // 거부 문장에 있어야 하는 말. 빈 문자열이면 등록을 시작한다
		took    time.Duration
	}{
		{"올바른 코드는 바로 시작한다", func(context.Context) error { return nil }, "", 0},
		{"확인하지 못해도 시작한다", func(context.Context) error { return &home.CommissionError{Reason: home.ReasonOther} }, "", 0},
		{"6초 안에 답이 없으면 시작한다", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, "", 6 * time.Second},
		{"검사 숫자가 틀린 코드는 거부한다", func(context.Context) error { return &home.CommissionError{Reason: home.ReasonInvalidCode} }, "코드가 올바르지", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, ctrl := connected(t)
				ctrl.parse = func(ctx context.Context) (home.PairingCode, error) { return testPairing, tt.parse(ctx) }
				ctrl.commission = func(context.Context, string) (home.Node, error) { return plugNamed(5, "P"), nil }
				begin := time.Now()
				_, err := s.Commission(testCode)
				if took := time.Since(begin); took != tt.took {
					t.Errorf("%v 걸렸다, want %v", took, tt.took)
				}
				synctest.Wait()
				if got := s.Snapshot().Commissions; (len(got) == 0) != (tt.refused != "") {
					t.Errorf("등록 작업 %+v", got)
				}
				checkRefused(t, err, tt.refused)
			})
		})
	}
}

// checkRefused 의 want 는 거부 문장에 있어야 하는 말이다. 빈 문자열이면 거부하지 않아야 한다.
func checkRefused(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" && err == nil {
		return
	}
	if want == "" || !errors.Is(err, home.ErrInvalid) || !strings.Contains(err.Error(), want) ||
		strings.HasPrefix(err.Error(), home.ErrInvalid.Error()) {
		t.Errorf("err=%v, want 거부 문장 %q", err, want)
	}
}

func TestCommissionRefusesRegisteredDevice(t *testing.T) {
	const refused = "이미 Alfredo에 등록한 기기입니다: 거실."
	registered := plugNamed(5, "P")
	offline := registered
	offline.Available = false
	otherFabric := home.ControllerInfo{Version: "test", FabricID: 2}
	parsesTo := func(p home.PairingCode) func(*home.Service, *fakeController) {
		return func(_ *home.Service, ctrl *fakeController) {
			ctrl.parse = func(context.Context) (home.PairingCode, error) { return p, nil }
		}
	}
	tests := []struct {
		name string
		then func(*home.Service, *fakeController) // 거실을 등록한 뒤
		want string
	}{
		{"같은 코드", func(*home.Service, *fakeController) {}, refused},
		{"PIN 이 다른 코드는 받는다", parsesTo(home.PairingCode{ShortDiscriminator: 15, PIN: 20202022}), ""},
		{"discriminator 가 다른 코드는 받는다", parsesTo(home.PairingCode{ShortDiscriminator: 14, PIN: 20202021}), ""},
		{"오프라인이면 초기화했을 수 있어 받는다", func(_ *home.Service, c *fakeController) { c.handler.NodeChanged(offline) }, ""},
		{"Alfredo 에서 지웠으면 받는다", func(s *home.Service, _ *fakeController) { s.RemoveNode(context.Background(), 5) }, ""},
		{"지운 번호를 다른 기기가 받아도 옛 코드로 막지 않는다", func(_ *home.Service, c *fakeController) {
			c.handler.NodeRemoved(5)
			c.handler.NodeChanged(registered)
		}, ""},
		{"다른 fabric 의 같은 번호는 다른 기기다", func(_ *home.Service, c *fakeController) {
			c.handler.Connected(otherFabric, []home.Node{registered})
		}, ""},
	}
	for _, tt := range tests {
		for _, restart := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/다시 켬=%t", tt.name, restart), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					dir := t.TempDir()
					s, ctrl := newService(t, dir)
					ctrl.handler.Connected(testInfo, nil)
					ctrl.commission = func(context.Context, string) (home.Node, error) { return registered, nil }
					if _, err := s.Commission(testCode); err != nil {
						t.Fatal(err)
					}
					synctest.Wait()
					if _, err := s.Rename(t.Context(), "5-1", "거실"); err != nil {
						t.Fatal(err)
					}
					if restart {
						s, ctrl = newService(t, dir)
						ctrl.handler.Connected(testInfo, []home.Node{registered})
					}
					ctrl.commission = func(context.Context, string) (home.Node, error) { return plugNamed(6, "Q"), nil }
					synctest.Wait()
					tt.then(s, ctrl)
					_, err := s.Commission(testCode)
					synctest.Wait()
					checkRefused(t, err, tt.want)
				})
			})
		}
	}
}

func TestRemovedDeviceIsForgottenAfterRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		s, ctrl := newService(t, dir)
		ctrl.handler.Connected(testInfo, nil)
		ctrl.commission = func(context.Context, string) (home.Node, error) { return plugNamed(5, "P"), nil }
		if _, err := s.Commission(testCode); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		ctrl.handler.NodeRemoved(5)
		synctest.Wait()

		again, ctrl := newService(t, dir)
		ctrl.handler.Connected(testInfo, []home.Node{plugNamed(5, "다른 기기")})
		ctrl.commission = func(context.Context, string) (home.Node, error) { return plugNamed(6, "P"), nil }
		if _, err := again.Commission(testCode); err != nil {
			t.Errorf("지운 기기의 코드를 거부했다: %v", err)
		}
		synctest.Wait()
	})
}

func TestCommissionSucceedsWhenPairingCannotBeSaved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "file")
		s, ctrl := newService(t, dir)
		if err := os.WriteFile(dir, nil, 0o600); err != nil { // 폴더 자리에 파일이 있다
			t.Fatal(err)
		}
		ctrl.handler.Connected(testInfo, nil)
		ctrl.commission = func(context.Context, string) (home.Node, error) { return plugNamed(5, "P"), nil }
		if _, err := s.Commission(testCode); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if c := s.Snapshot().Commissions[0]; c.Status != home.CommissionSucceeded {
			t.Errorf("작업 %+v", c)
		}
	})
}

func TestOnlyOneCommissionStarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, ctrl := connected(t)
		ctrl.parse = func(context.Context) (home.PairingCode, error) { time.Sleep(3 * time.Second); return testPairing, nil }
		ctrl.commission = func(context.Context, string) (home.Node, error) {
			time.Sleep(time.Minute)
			return plugNamed(5, "P"), nil
		}
		first := make(chan error, 1)
		go func() { _, err := s.Commission(testCode); first <- err }()
		synctest.Wait()
		for _, when := range []string{"확인하는 동안", "등록하는 동안"} {
			begin := time.Now()
			if _, err := s.Commission(testCode); !errors.Is(err, home.ErrInvalid) || time.Since(begin) != 0 {
				t.Errorf("%s: %v 뒤 err=%v", when, time.Since(begin), err)
			}
			time.Sleep(4 * time.Second)
		}
		if err := <-first; err != nil {
			t.Errorf("먼저 온 요청: %v", err)
		}
		if got := len(s.Snapshot().Commissions); got != 1 {
			t.Errorf("작업 %d개", got)
		}
		time.Sleep(time.Minute)
	})
}

func TestCommissionHistoryKeepsLastTen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, ctrl := connected(t)
		ctrl.commission = func(context.Context, string) (home.Node, error) {
			return home.Node{}, &home.CommissionError{Reason: home.ReasonOther}
		}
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
		dir := t.TempDir()
		s, ctrl := newService(t, dir)
		ctrl.handler.Connected(testInfo, nil)
		tried := make(chan struct{})
		ctrl.parse = func(context.Context) (home.PairingCode, error) {
			return home.PairingCode{}, fmt.Errorf("parse %s: 실패", testCode)
		}
		ctrl.commission = func(_ context.Context, code string) (home.Node, error) {
			<-tried
			return home.Node{}, &home.CommissionError{Reason: home.ReasonOther, Detail: "commission " + code}
		}
		_, invalid := s.Commission(testCode + "9")
		c, err := s.Commission(testCode)
		if err != nil {
			t.Fatal(err)
		}
		_, busy := s.Commission(testCode)
		close(tried)
		synctest.Wait()

		ctrl.parse = nil
		ctrl.commission = func(context.Context, string) (home.Node, error) { return plugNamed(5, "P"), nil }
		if _, err := s.Commission(testCode); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		_, registered := s.Commission(testCode)
		file, err := os.ReadFile(filepath.Join(dir, "pairings.json"))
		if err != nil {
			t.Fatal(err)
		}
		if invalid == nil || busy == nil || registered == nil || log.Len() == 0 {
			t.Fatalf("확인할 것이 없다: %v, %v, %v, 로그 %d바이트", invalid, busy, registered, log.Len())
		}
		for where, text := range map[string]string{
			"로그": log.String(), "형식 오류": invalid.Error(), "중복 오류": busy.Error(), "이미 등록함": registered.Error(),
			"응답": toJSON(t, c), "스냅샷": toJSON(t, s.Snapshot()), "등록 기록 파일": string(file),
		} {
			for _, secret := range []string{testCode, "20202021"} {
				if strings.Contains(text, secret) {
					t.Errorf("%s 에 페어링 코드가 있다: %s", where, text)
				}
			}
		}
	})
}
