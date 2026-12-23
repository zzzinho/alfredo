package home_test

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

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
			nameMap{"1-1": "2-1 2", "2-1": "P"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, _ := connected(t, tt.nodes...)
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "labels.json")
			nodes := []home.Node{plugNamed(1, "P"), plugNamed(2, "P")}
			s, ctrl := newService(t, path)
			ctrl.handler.Connected("test", nodes)
			d, err := s.Rename("2-1", tt.input)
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
			again, ctrl := newService(t, path)
			ctrl.handler.Connected("test", nodes)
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
		{"없는 기기", "9-1", "거실", home.ErrNotFound},
		{"대소문자와 공백만 다른 남의 이름", "2-1", "caf\u00e9LAMP", home.ErrNameTaken},
		{"정규화만 다른 남의 이름", "2-1", "Cafe\u0301 Lamp", home.ErrNameTaken},
		{"남의 ID", "2-1", "1-1", home.ErrNameTaken},
	}
	s, _ := connected(t, plugNamed(1, "Caf\u00e9 Lamp"), plugNamed(2, "P"))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := s.Rename(tt.id, tt.input); !errors.Is(err, tt.want) {
				t.Errorf("err=%v, want %v", err, tt.want)
			}
			if got := names(s)["2-1"]; got != "P" {
				t.Errorf("이름이 %q 로 바뀌었다", got)
			}
		})
	}
}

func TestRenameKeepsOldNameWhenSaveFails(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "file")
	s, ctrl := newService(t, filepath.Join(dir, "labels.json"))
	ctrl.handler.Connected("test", []home.Node{plugNamed(1, "P")})
	if err := os.WriteFile(dir, nil, 0o600); err != nil { // 폴더 자리에 파일이 있다
		t.Fatal(err)
	}
	if _, err := s.Rename("1-1", "거실"); err == nil {
		t.Error("저장에 실패했는데 오류가 없다")
	}
	if got := names(s)["1-1"]; got != "P" {
		t.Errorf("이름 %q", got)
	}
}

func TestNewServiceRejectsBrokenLabels(t *testing.T) {
	path := filepath.Join(t.TempDir(), "labels.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := home.NewService(&fakeController{}, path); err == nil {
		t.Error("깨진 이름 파일을 조용히 받아들였다. 다음 저장이 이름을 모두 지운다")
	}
}

func TestSavedNameLifetime(t *testing.T) {
	other := plugNamed(12, "다른 것")
	tests := []struct {
		name string
		gone func(h home.Handler)
		want string
	}{
		{"재접속 목록에 잠깐 없던 기기는 이름을 지킨다", func(h home.Handler) { h.Connected("test", []home.Node{other}) }, "거실"},
		{"삭제된 기기의 이름은 지운다", func(h home.Handler) { h.NodeRemoved(1) }, "P"},
		{"목록에 없는 사이 삭제돼도 이름을 지운다", func(h home.Handler) { h.Connected("test", nil); h.NodeRemoved(1) }, "P"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "labels.json")
			nodes := []home.Node{plugNamed(1, "P"), other}
			s, ctrl := newService(t, path)
			ctrl.handler.Connected("test", nodes)
			for id, name := range (nameMap{"1-1": "거실", "12-1": "부엌"}) {
				if _, err := s.Rename(id, name); err != nil {
					t.Fatal(err)
				}
			}
			tt.gone(ctrl.handler)
			ctrl.handler.Connected("test", nodes)
			again, ctrl := newService(t, path)
			ctrl.handler.Connected("test", nodes)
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
	a, b := plugNamed(1, "A"), plugNamed(2, "B")
	s, ctrl := connected(t, a, b)
	if _, err := s.Rename("1-1", "거실"); err != nil {
		t.Fatal(err)
	}
	ctrl.handler.Connected("test", []home.Node{b})
	if _, err := s.Rename("2-1", "거실"); err != nil {
		t.Fatal(err)
	}
	ctrl.handler.Connected("test", []home.Node{a, b})
	if got, want := names(s), (nameMap{"1-1": "거실", "2-1": "거실 2"}); !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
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
	s, _ := connected(t, append(fixtureNodes(t), plugNamed(6, "거실"))...)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, err := s.Find(tt.input)
			if d.ID != tt.want || !errors.Is(err, tt.err) {
				t.Errorf("got %q %v", d.ID, err)
			}
		})
	}
}
