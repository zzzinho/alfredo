package home

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

const (
	commissionTimeout = 3*time.Minute + 30*time.Second
	commissionHistory = 10
)

var (
	manualCode = regexp.MustCompile(`^(\d{11}|\d{21})$`)
	qrCode     = regexp.MustCompile(`^MT:[0-9A-Z.\-]+$`)
)

var commissionFailures = map[CommissionReason]string{
	ReasonInvalidCode:   "페어링 코드가 올바르지 않습니다. 기기나 설명서에 적힌 코드를 다시 확인해 입력해 주세요.",
	ReasonNotDiscovered: "기기를 찾지 못했습니다. 기기가 켜져 있고 같은 네트워크에 있는지 확인하고, 등록 대기 상태로 만든 뒤 다시 시도해 주세요.",
	ReasonWrongPasscode: "코드가 이 기기의 것이 아닙니다. 등록하려는 기기에 적힌 코드인지 확인해 주세요.",
	ReasonTimeout:       "기기가 제시간에 응답하지 않았습니다. 잠시 뒤에도 목록에 나타나지 않으면 기기를 껐다 켜고 다시 시도해 주세요.",
	ReasonAttestation:   "기기의 Matter 인증서를 확인하지 못해 등록하지 않았습니다. 정식 인증을 받은 제품인지 확인해 주세요.",
	ReasonOther:         "기기를 등록하지 못했습니다. 기기를 등록 대기 상태로 되돌린 뒤 다시 시도해 주세요. 계속 실패하면 서버 로그를 확인해 주세요.",
}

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

func (s *Service) Commission(input string) (Commission, error) {
	code, err := parseCode(input)
	if err != nil {
		return Commission{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.commissions, func(c Commission) bool { return c.Status == CommissionRunning }) {
		return Commission{}, fmt.Errorf("%w. 다른 기기를 등록하고 있습니다. 끝난 뒤 다시 시도해 주세요", ErrInvalid)
	}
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
	go s.runCommission(c, code)
	return c, nil
}

func (s *Service) runCommission(c Commission, code string) {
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
		var names []string
		for _, d := range s.devices {
			if d.NodeID == node.ID {
				c.DeviceIDs = append(c.DeviceIDs, d.ID)
				names = append(names, d.Name)
			}
		}
		c.Status = CommissionSucceeded
		c.Message = fmt.Sprintf("등록했습니다: %s. 부르기 쉬운 이름으로 바꿔 보세요.", strings.Join(names, ", "))
	}
	// 도는 작업은 하나뿐이고 늘 마지막이다.
	s.commissions[len(s.commissions)-1] = c
	s.publish(Event{Commission: &c})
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
