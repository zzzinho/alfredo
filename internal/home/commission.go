package home

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/zzzinho/alfredo/internal/jsonfile"
)

const (
	commissionTimeout = 3*time.Minute + 30*time.Second
	commissionHistory = 10

	// 웹 UI 는 요청을 20초까지 기다린다. 둘을 더해 그보다 짧아야 한다.
	connectTimeout  = 10 * time.Second
	precheckTimeout = 6 * time.Second

	reconnectEvery = 500 * time.Millisecond
)

var (
	manualCode = regexp.MustCompile(`^(\d{11}|\d{21})$`)
	qrCode     = regexp.MustCompile(`^MT:[0-9A-Z.\-]+$`)
)

var commissionFailures = map[CommissionReason]string{
	ReasonInvalidCode:   "페어링 코드가 올바르지 않습니다. 기기나 설명서에 적힌 코드를 다시 확인해 입력해 주세요.",
	ReasonNotDiscovered: "기기를 찾지 못했습니다. 기기가 켜져 있고 같은 네트워크에 있는지 확인하고, 등록 대기 상태로 만든 뒤 다시 시도해 주세요.",
	ReasonWrongPasscode: "코드가 이 기기의 것이 아닙니다. 등록하려는 기기에 적힌 코드인지 확인해 주세요.",
	ReasonTimeout:       "기기가 제시간에 응답하지 않았습니다. 잠시 뒤에도 목록에 나타나지 않으면 기기를 껐다 켜고 다시 시도해 주세요. 이미 등록했거나 등록 대기 상태가 아닌 기기일 수도 있습니다.",
	ReasonAttestation:   "기기의 Matter 인증서를 확인하지 못해 등록하지 않았습니다. 정식 인증을 받은 제품인지 확인해 주세요.",
	ReasonOther:         "기기를 등록하지 못했습니다. 기기를 등록 대기 상태로 되돌린 뒤 다시 시도해 주세요. 계속 실패하면 서버 로그를 확인해 주세요.",
}

// refusal 은 등록을 시작하지 않은 이유를 온전한 문장으로 담은 ErrInvalid 다.
type refusal string

func (r refusal) Error() string        { return string(r) }
func (r refusal) Is(target error) bool { return target == ErrInvalid }

// parseCode 의 오류에는 입력한 코드를 담지 않는다.
func parseCode(input string) (string, error) {
	code := strings.ToUpper(strings.Join(strings.Fields(input), ""))
	if qrCode.MatchString(code) {
		return code, nil // QR 문자열에서는 하이픈도 데이터다
	}
	code = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Pd, r) {
			return -1
		}
		return r
	}, code)
	if manualCode.MatchString(code) {
		return code, nil
	}
	return "", fmt.Errorf("%w. 페어링 코드는 숫자 11자리나 21자리, 또는 MT: 로 시작하는 QR 문자열입니다", ErrInvalid)
}

// Commission 은 컨트롤러에 연결하고 코드를 확인한 뒤 등록 작업을 시작한다.
// 최대 connectTimeout + precheckTimeout 만큼 걸린다. 화면을 닫아도 등록은 이어지도록 호출자의 ctx 를 받지 않는다.
func (s *Service) Commission(input string) (Commission, error) {
	code, err := parseCode(input)
	if err != nil {
		return Commission{}, err
	}
	if !s.beginStarting() {
		return Commission{}, refusal("다른 기기를 등록하고 있습니다. 끝난 뒤 다시 시도해 주세요")
	}
	defer s.endStarting()
	if err := s.awaitController(); err != nil {
		return Commission{}, err
	}
	fingerprint, err := s.precheck(code)
	if err != nil {
		return Commission{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.status.Connected {
		return Commission{}, ErrControllerDown
	}
	c := Commission{
		ID:        rand.Text(),
		Status:    CommissionRunning,
		Message:   "기기를 찾아 등록하고 있습니다. 몇 분 걸릴 수 있으니 기기를 켜 두세요.",
		StartedAt: time.Now(),
	}
	s.commissions = append(s.commissions, c)
	if extra := len(s.commissions) - commissionHistory; extra > 0 {
		s.commissions = slices.Delete(s.commissions, 0, extra)
	}
	s.publish(Event{Commission: &c})
	go s.runCommission(c, code, fingerprint)
	return c, nil
}

// beginStarting 은 확인하는 중이거나 도는 등록이 있으면 false 다.
func (s *Service) beginStarting() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.starting || slices.ContainsFunc(s.commissions, func(c Commission) bool { return c.Status == CommissionRunning }) {
		return false
	}
	s.starting = true
	return true
}

func (s *Service) endStarting() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.starting = false
}

func (s *Service) awaitController() error {
	deadline := time.Now().Add(connectTimeout)
	for !s.connected() {
		if !time.Now().Before(deadline) {
			return ErrControllerDown
		}
		s.ctrl.Reconnect()
		time.Sleep(reconnectEvery)
	}
	return nil
}

func (s *Service) connected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status.Connected
}

// precheck 는 기다려도 등록되지 않을 코드를 미리 거부한다. 확인하지 못하면 등록을 막지 않는다.
// 코드를 풀지 못했으면 지문은 빈 문자열이다.
func (s *Service) precheck(code string) (fingerprint string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), precheckTimeout)
	defer cancel()
	pairing, err := s.ctrl.ParseCode(ctx, code)
	if ce, ok := errors.AsType[*CommissionError](err); ok && ce.Reason == ReasonInvalidCode {
		return "", refusal(commissionFailures[ReasonInvalidCode])
	}
	if err != nil {
		slog.Warn("등록 전 확인을 건너뜀", "err", strings.ReplaceAll(err.Error(), code, "[코드]"))
		return "", nil
	}
	fingerprint = pairing.fingerprint()
	if names, ok := s.registeredWith(fingerprint); ok {
		return "", refusal(fmt.Sprintf("이미 Alfredo에 등록한 기기입니다: %s. 기기를 초기화했다면 Alfredo에서 먼저 삭제한 뒤 다시 등록해 주세요.", strings.Join(names, ", ")))
	}
	return fingerprint, nil
}

// registeredWith 는 그 코드로 등록했고 지금 응답하는 노드의 기기 이름을 준다.
// 오프라인 노드는 초기화한 기기일 수 있어 넘어간다.
func (s *Service) registeredWith(fingerprint string) (names []string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for node, f := range s.pairings[s.fabric] {
		if f == fingerprint && s.nodes[node].Available {
			_, names = s.nodeDevices(node)
			return names, true
		}
	}
	return nil, false
}

// fingerprint 는 같은 기기의 QR 코드와 숫자 코드에서 같다.
// 원문을 그대로 적지 않으려는 것일 뿐이다. 값이 짧아 모두 대입해 보면 PIN 을 알아낼 수 있다.
func (p PairingCode) fingerprint() string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%d:%d", p.ShortDiscriminator, p.PIN)))
}

func (s *Service) runCommission(c Commission, code, fingerprint string) {
	ctx, cancel := context.WithTimeout(context.Background(), commissionTimeout)
	defer cancel()
	node, err := s.ctrl.Commission(ctx, code)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		slog.Warn("기기 등록 실패", "commission", c.ID, "err", strings.ReplaceAll(err.Error(), code, "[코드]"))
		c.Status, c.Message = CommissionFailed, commissionFailure(err)
	} else {
		// 이벤트가 먼저 왔으면 그쪽이 더 새 값이다.
		if _, ok := s.nodes[node.ID]; !ok {
			s.putNode(node)
			s.refresh()
		}
		s.savePairing(node.ID, fingerprint)
		var names []string
		c.DeviceIDs, names = s.nodeDevices(node.ID)
		c.Status = CommissionSucceeded
		c.Message = fmt.Sprintf("등록했습니다: %s. 부르기 쉬운 이름으로 바꿔 보세요.", strings.Join(names, ", "))
	}
	// 도는 작업은 하나뿐이고 늘 마지막이다.
	s.commissions[len(s.commissions)-1] = c
	s.publish(Event{Commission: &c})
}

// 아래 두 메서드는 mu 를 잡고 부른다.

func (s *Service) savePairing(node uint64, fingerprint string) {
	if fingerprint == "" {
		return
	}
	if s.pairings[s.fabric] == nil {
		s.pairings[s.fabric] = map[uint64]string{}
	}
	s.pairings[s.fabric][node] = fingerprint
	if err := jsonfile.Save(s.pairingsPath, s.pairings); err != nil {
		slog.Error("등록 기록을 저장하지 못함. 다시 켜면 이미 등록한 기기인지 미리 알 수 없음", "node", node, "err", err)
	}
}

func (s *Service) nodeDevices(node uint64) (ids []DeviceID, names []string) {
	for _, d := range s.devices {
		if d.NodeID == node {
			ids = append(ids, d.ID)
			names = append(names, d.Name)
		}
	}
	return ids, names
}

func commissionFailure(err error) string {
	if errors.Is(err, ErrControllerDown) {
		return "Matter 컨트롤러와 연결이 끊겨 등록 결과를 알 수 없습니다. 다시 연결된 뒤에도 기기가 목록에 없으면 다시 시도해 주세요."
	}
	reason := ReasonOther
	if ce, ok := errors.AsType[*CommissionError](err); ok {
		reason = ce.Reason
	} else if errors.Is(err, ErrTimeout) || errors.Is(err, context.DeadlineExceeded) {
		reason = ReasonTimeout
	}
	if message, ok := commissionFailures[reason]; ok {
		return message
	}
	return commissionFailures[ReasonOther]
}

func (c Commission) clone() Commission {
	c.DeviceIDs = slices.Clone(c.DeviceIDs)
	return c
}
