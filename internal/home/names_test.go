package home_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/zzzinho/alfredo/internal/home"
)

type nameMap = map[home.DeviceID]string

func TestDefaultNames(t *testing.T) {
	tests := []struct {
		name  string
		nodes []home.Node
		want  nameMap
	}{
		{"NodeLabel 이 제품명보다 앞선다", []home.Node{with(plugNamed(5, "P"), attrs{"0/40/5": `" 거실 "`})}, nameMap{"5-1": "거실"}},
		{"NodeLabel 이 비면 제품명이다", []home.Node{with(plugNamed(5, "P"), attrs{"0/40/5": `""`})}, nameMap{"5-1": "P"}},
		{"둘 다 없으면 종류 이름이다", []home.Node{with(plugNamed(5, ""), attrs{"0/40/3": "null"})}, nameMap{"5-1": "플러그"}},
		{"한 노드의 여러 기기는 종류로 구분한다", []home.Node{fixtureNode(t, sensor)},
			nameMap{"4-1": "R2 sensor 문 열림 센서", "4-2": "R2 sensor 온도 센서", "4-3": "R2 sensor 습도 센서"}},
		{"겹치면 뒤 기기에 번호를 붙인다", []home.Node{plugNamed(11, "P"), plugNamed(9, "P"), plugNamed(10, "p")},
			nameMap{"9-1": "P", "10-1": "p 2", "11-1": "P 3"}},
		{"번호를 붙인 이름도 겹치지 않는다", []home.Node{plugNamed(1, "P 2"), plugNamed(2, "P"), plugNamed(3, "P")},
			nameMap{"1-1": "P 2", "2-1": "P", "3-1": "P 3"}},
		{"다른 기기의 ID 는 이름이 되지 않는다", []home.Node{plugNamed(1, "2-1"), plugNamed(2, "P")},
			nameMap{"1-1": "플러그 2-1", "2-1": "P"}},
		{"기기가 알려 준 긴 이름은 100자에서 자른다", []home.Node{plugNamed(1, strings.Repeat("가", 5000))},
			nameMap{"1-1": strings.Repeat("가", 100)}},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			s, _ := settled(t, tt.nodes...)
			if got := names(s); !maps.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRename(t *testing.T) {
	const nfdLiving = "\u1100\u1165\u1109\u1175\u11af" // 풀어쓴 "거실"
	tests := []struct {
		name  string
		input string
		want  nameMap
	}{
		{"앞뒤 공백을 없앤다", "  거실 등 ", nameMap{"1-1": "P", "2-1": "거실 등"}},
		{"자기 이름은 다시 쓸 수 있다", "p2", nameMap{"1-1": "P", "2-1": "p2"}},
		{"풀어쓴 한글은 합쳐서 저장한다", nfdLiving, nameMap{"1-1": "P", "2-1": "거실"}},
		{"제어 문자와 폭 없는 공백은 없앤다", "\u200b거\x07실\n등", nameMap{"1-1": "P", "2-1": "거실 등"}},
		{"100자까지 쓸 수 있다", strings.Repeat("가", 100), nameMap{"1-1": "P", "2-1": strings.Repeat("가", 100)}},
		{"합친 이모지는 그대로 둔다", "👩\u200d🍳 등", nameMap{"1-1": "P", "2-1": "👩\u200d🍳 등"}},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			dir := t.TempDir()
			nodes := []home.Node{plugNamed(1, "P"), plugNamed(2, "P")}
			s, ctrl := newService(t, dir)
			ctrl.handler.Connected(testInfo, nodes)
			synctest.Wait()
			d, err := s.Rename(t.Context(), "2-1", tt.input)
			if err != nil {
				t.Fatal(err)
			}
			if d.ID != "2-1" || d.Name != tt.want["2-1"] {
				t.Errorf("돌려준 기기 %s %q", d.ID, d.Name)
			}
			if len(ctrl.sent) != 0 {
				t.Errorf("이름을 기기에 썼다: %v", ctrl.sent)
			}
			// 새로 띄운 서비스도 같은 이름을 본다.
			again, ctrl := newService(t, dir)
			ctrl.handler.Connected(testInfo, nodes)
			synctest.Wait()
			for _, svc := range []*home.Service{s, again} {
				if got := names(svc); !maps.Equal(got, tt.want) {
					t.Errorf("got %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestRenameRefuses(t *testing.T) {
	tests := []struct {
		name  string
		id    home.DeviceID
		input string
		want  error
	}{
		{"빈 이름", "2-1", " \t", home.ErrInvalid},
		{"보이지 않는 문자뿐인 이름", "2-1", "\u200b\x07\u200d", home.ErrInvalid},
		{"100자를 넘는 이름", "2-1", strings.Repeat("가", 101), home.ErrInvalid},
		{"없는 기기", "9-1", "거실", home.ErrNotFound},
		{"대소문자와 공백만 다른 남의 이름", "2-1", "caf\u00e9LAMP", home.ErrNameTaken},
		{"정규화만 다른 남의 이름", "2-1", "Cafe\u0301 Lamp", home.ErrNameTaken},
		{"나중에 다른 기기의 것이 될 수 있는 ID", "2-1", "7-1", home.ErrNameTaken},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			s, _ := settled(t, plugNamed(1, "Caf\u00e9 Lamp"), plugNamed(2, "P"))
			if _, err := s.Rename(t.Context(), tt.id, tt.input); !errors.Is(err, tt.want) {
				t.Errorf("err=%v, want %v", err, tt.want)
			}
			if got := names(s)["2-1"]; got != "P" {
				t.Errorf("이름이 %q 로 바뀌었다", got)
			}
		})
	}
}

func TestRenameKeepsOldNameWhenSaveFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "file")
		s, ctrl := newService(t, dir)
		ctrl.handler.Connected(testInfo, []home.Node{plugNamed(1, "P")})
		synctest.Wait()
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dir, nil, 0o600); err != nil { // 폴더 자리에 파일이 있다
			t.Fatal(err)
		}
		if _, err := s.Rename(t.Context(), "1-1", "거실"); err == nil {
			t.Error("저장에 실패했는데 오류가 없다")
		}
		if got := names(s)["1-1"]; got != "P" {
			t.Errorf("이름 %q", got)
		}
	})
}

func TestNameStaysWithItsDevice(t *testing.T) {
	first, second := plugNamed(1, "P"), plugNamed(2, "P")
	rename := func(t *testing.T, s *home.Service, id home.DeviceID, name string) {
		if _, err := s.Rename(t.Context(), id, name); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name string
		do   func(*testing.T, *home.Service, home.Handler)
		want nameMap
	}{
		{"첫째의 이름을 바꿔도 둘째는 그대로다", func(t *testing.T, s *home.Service, _ home.Handler) { rename(t, s, "1-1", "거실") },
			nameMap{"1-1": "거실", "2-1": "P 2"}},
		{"첫째를 지워도 둘째는 그대로다", func(_ *testing.T, _ *home.Service, h home.Handler) { h.NodeRemoved(1) },
			nameMap{"2-1": "P 2"}},
		{"새 기기는 지금 보이지 않는 기기의 이름을 피한다", func(_ *testing.T, _ *home.Service, h home.Handler) {
			h.Connected(testInfo, []home.Node{second, plugNamed(3, "P")})
		}, nameMap{"2-1": "P 2", "3-1": "P 3"}},
		{"사용자가 고른 이름은 보이지 않던 기기가 내놓는다", func(t *testing.T, s *home.Service, h home.Handler) {
			h.Connected(testInfo, []home.Node{second})
			rename(t, s, "2-1", "P")
			h.NodeChanged(first)
		}, nameMap{"1-1": "P 2", "2-1": "P"}},
		{"기기의 제품명이 바뀌어도 그대로다", func(_ *testing.T, _ *home.Service, h home.Handler) { h.NodeChanged(plugNamed(1, "Q")) },
			nameMap{"1-1": "P", "2-1": "P 2"}},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			dir := t.TempDir()
			s, ctrl := newService(t, dir)
			ctrl.handler.Connected(testInfo, []home.Node{first, second})
			synctest.Wait()
			tt.do(t, s, ctrl.handler)
			synctest.Wait()
			var present []home.Node
			for id := range tt.want {
				var n uint64
				fmt.Sscanf(string(id), "%d-1", &n)
				present = append(present, plugNamed(n, "P"))
			}
			again, ctrl := newService(t, dir)
			ctrl.handler.Connected(testInfo, present)
			synctest.Wait()
			for when, svc := range map[string]*home.Service{"바로": s, "다시 켠 뒤": again} {
				if got := names(svc); !maps.Equal(got, tt.want) {
					t.Errorf("%s: got %v, want %v", when, got, tt.want)
				}
			}
		})
	}
}

// 컨트롤러의 저장소를 비우면 노드 번호가 1부터 다시 시작한다.
func TestNamesBelongToFabric(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		before := home.ControllerInfo{Version: "test", FabricID: 10487776089427418670}
		after := home.ControllerInfo{Version: "test", FabricID: 6437567941832208767}
		dir := t.TempDir()
		s, ctrl := newService(t, dir)
		ctrl.handler.Connected(before, []home.Node{plugNamed(1, "전구")})
		synctest.Wait()
		if _, err := s.Rename(t.Context(), "1-1", "거실 조명"); err != nil {
			t.Fatal(err)
		}

		again, ctrlAgain := newService(t, dir)
		for when, svc := range map[string]*home.Service{"켜 둔 채": s, "다시 켠 뒤": again} {
			h := ctrl.handler
			if svc == again {
				h = ctrlAgain.handler
			}
			h.Connected(after, []home.Node{plugNamed(1, "플러그")})
			synctest.Wait()
			if d, err := svc.Find(t.Context(), "거실 조명"); !errors.Is(err, home.ErrNotFound) {
				t.Errorf("%s: 예전 이름이 새 fabric 의 %s %q 을 가리킨다", when, d.ID, d.Product)
			}
			h.Connected(before, []home.Node{plugNamed(1, "전구")})
			synctest.Wait()
			if got := names(svc)["1-1"]; got != "거실 조명" {
				t.Errorf("%s: 예전 fabric 으로 돌아왔는데 이름이 %q", when, got)
			}
		}
	})
}

// 컨트롤러는 노드를 읽는 동안 attribute 가 빈 노드를 먼저 주고, 다 읽으면 전체를 다시 준다.
func TestNameWaitsUntilNodeIsRead(t *testing.T) {
	full := plugNamed(1, "P")
	tests := []struct {
		name  string
		early home.Node
	}{
		{"아무것도 읽지 않았다", node(1, nil)},
		{"제품명이 아직 없다", with(full, attrs{"0/40/3": ""})},
		{"기기 종류가 아직 없다", with(full, attrs{"1/29/0": ""})},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			s, ctrl := settled(t, tt.early)
			early := names(s)["1-1"]
			if early == "" {
				t.Error("읽는 동안에도 기기는 보여야 한다")
			}
			if d, err := s.Find(t.Context(), early); !errors.Is(err, home.ErrNotFound) {
				t.Errorf("임시 이름 %q 으로 %s 를 찾았다", early, d.ID)
			}
			ctrl.handler.NodeChanged(full)
			synctest.Wait()
			if got := names(s)["1-1"]; got != "P" {
				t.Errorf("다 읽은 뒤의 이름 %q", got)
			}
		})
	}
}

func TestDeviceAppearsWhenNameCannotBeSaved(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "file")
		s, ctrl := newService(t, dir)
		if err := os.WriteFile(dir, nil, 0o600); err != nil { // 폴더 자리에 파일이 있다
			t.Fatal(err)
		}
		ctrl.handler.Connected(testInfo, []home.Node{plugNamed(1, "P"), plugNamed(2, "P")})
		synctest.Wait()
		ctrl.handler.NodeRemoved(1)
		synctest.Wait()
		if got, want := names(s), (nameMap{"2-1": "P 2"}); !maps.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
}

func TestSavedNameLifetime(t *testing.T) {
	other := plugNamed(12, "다른 것")
	tests := []struct {
		name string
		gone func(h home.Handler)
		want string
	}{
		{"재접속 목록에 잠깐 없던 기기는 이름을 지킨다", func(h home.Handler) { h.Connected(testInfo, []home.Node{other}) }, "거실"},
		{"삭제된 기기의 이름은 지운다", func(h home.Handler) { h.NodeRemoved(1) }, "P"},
		{"목록에 없는 사이 삭제돼도 이름을 지운다", func(h home.Handler) { h.Connected(testInfo, nil); h.NodeRemoved(1) }, "P"},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			dir := t.TempDir()
			nodes := []home.Node{plugNamed(1, "P"), other}
			s, ctrl := newService(t, dir)
			ctrl.handler.Connected(testInfo, nodes)
			synctest.Wait()
			for id, name := range (nameMap{"1-1": "거실", "12-1": "부엌"}) {
				if _, err := s.Rename(t.Context(), id, name); err != nil {
					t.Fatal(err)
				}
			}
			tt.gone(ctrl.handler)
			ctrl.handler.Connected(testInfo, nodes)
			synctest.Wait()
			again, ctrl := newService(t, dir)
			ctrl.handler.Connected(testInfo, nodes)
			synctest.Wait()
			want := nameMap{"1-1": tt.want, "12-1": "부엌"}
			for _, svc := range []*home.Service{s, again} {
				if got := names(svc); !maps.Equal(got, want) {
					t.Errorf("got %v, want %v", got, want)
				}
			}
		})
	}
}

func TestNameStaysUniqueWhenAbsentDeviceReturns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := plugNamed(1, "A"), plugNamed(2, "B")
		s, ctrl := settled(t, a, b)
		if _, err := s.Rename(t.Context(), "1-1", "거실"); err != nil {
			t.Fatal(err)
		}
		ctrl.handler.Connected(testInfo, []home.Node{b})
		if _, err := s.Rename(t.Context(), "2-1", "거실"); err != nil {
			t.Fatal(err)
		}
		ctrl.handler.Connected(testInfo, []home.Node{a, b})
		synctest.Wait()
		if got, want := names(s), (nameMap{"1-1": "A", "2-1": "거실"}); !maps.Equal(got, want) {
			t.Errorf("got %v, want %v", got, want)
		}
	})
}

func TestFind(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  home.DeviceID
		err   error
	}{
		{"ID", "4-2", "4-2", nil},
		{"이름의 공백과 대소문자는 무시한다", " r2 PLUG", "5-1", nil},
		{"풀어쓴 한글로도 찾는다", "\u1100\u1165\u1109\u1175\u11af", "6-1", nil},
		{"없는 이름", "안방", "", home.ErrNotFound},
		{"빈 이름", "", "", home.ErrNotFound},
	}
	for _, tt := range tests {
		bubble(t, tt.name, func(t *testing.T) {
			s, _ := settled(t, append(fixtureNodes(t), plugNamed(6, "거실"))...)
			d, err := s.Find(t.Context(), tt.input)
			if d.ID != tt.want || !errors.Is(err, tt.err) {
				t.Errorf("got %q %v", d.ID, err)
			}
		})
	}
}
