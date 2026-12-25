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
)

const (
	commissionTimeout = 3*time.Minute + 30*time.Second
	// commissionLease 안에 확인과 등록이 모두 끝나야 한다.
	commissionLease = 4 * time.Minute

	// 웹 UI 는 요청을 20초까지 기다린다. 둘과 자리 잡기, 시작 기록(storeTimeout 씩)을 더해 그보다 짧아야 한다.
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

// Commission 은 자리를 잡고, 컨트롤러에 연결하고, 코드를 확인한 뒤 등록 작업을 시작한다.
// 화면을 닫아도 등록은 이어지도록 호출자의 ctx 를 받지 않는다.
func (s *Service) Commission(input string) (Commission, error) {
	code, err := parseCode(input)
	if err != nil {
		return Commission{}, err
	}
	id, expires := rand.Text(), time.Now().Add(commissionLease)
	release := func(ctx context.Context) error { return s.registry.ReleaseCommission(ctx, id) }
	err = callStore(context.Background(), func(ctx context.Context) error {
		return s.registry.ReserveCommission(ctx, id, commissionLease)
	})
	if errors.Is(err, ErrCommissionBusy) {
		return Commission{}, err
	}
	if err != nil {
		go retryUntil(expires, release) // 답만 받지 못했고 자리는 잡혔을 수 있다
		return Commission{}, err
	}
	fingerprint, err := s.preflight(code)
	if err != nil {
		if callStore(context.Background(), release) != nil {
			go retryUntil(expires, release)
		}
		return Commission{}, err
	}

	c := Commission{
		ID:        id,
		Status:    CommissionRunning,
		Message:   "기기를 찾아 등록하고 있습니다. 몇 분 걸릴 수 있으니 기기를 켜 두세요.",
		StartedAt: time.Now(),
	}
	if err := callStore(context.Background(), s.saving(c)); err != nil {
		// 답만 받지 못했고 시작한 것으로 기록됐을 수 있다. 그러면 자리를 풀 수 없고 끝난 것으로 기록해야 한다.
		c.Status, c.Message = CommissionFailed, "저장소에 기록하지 못해 등록을 시작하지 않았습니다. 다시 시도해 주세요."
		go retryUntil(expires, s.saving(c))
		return Commission{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.edits++
	if !slices.ContainsFunc(s.commissions, func(o Commission) bool { return o.ID == id }) { // follow 가 먼저 읽었을 수 있다
		s.commissions = append(s.commissions, c)
		s.publish(Event{Commission: &c})
	}
	go s.runCommission(c, code, fingerprint, expires)
	return c, nil
}

func (s *Service) saving(c Commission) func(context.Context) error {
	return func(ctx context.Context) error { return s.registry.SaveCommission(ctx, c) }
}

// retryUntil 은 성공하거나 deadline 이 될 때까지 간격을 늘려 가며 do 를 부른다.
func retryUntil(deadline time.Time, do func(context.Context) error) {
	for delay := minRetry; ; delay = min(delay*2, maxRetry) {
		err := callStore(context.Background(), do)
		if err == nil {
			return
		}
		if time.Until(deadline) <= delay {
			slog.Error("등록 작업을 저장소에 기록하지 못함", "err", err)
			return
		}
		time.Sleep(delay)
	}
}

// preflight 는 등록을 시작해도 되는지 확인하고 코드의 지문을 준다. 최대 connectTimeout + precheckTimeout 만큼 걸린다.
func (s *Service) preflight(code string) (fingerprint string, err error) {
	if err := s.awaitController(); err != nil {
		return "", err
	}
	if fingerprint, err = s.precheck(code); err != nil {
		return "", err
	}
	if !s.connected() {
		return "", ErrControllerDown
	}
	return fingerprint, nil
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
	names, ok, err := s.registeredWith(ctx, fingerprint)
	if err != nil {
		return "", err
	}
	if ok {
		return "", refusal(fmt.Sprintf("이미 Alfredo에 등록한 기기입니다: %s. 기기를 초기화했다면 Alfredo에서 먼저 삭제한 뒤 다시 등록해 주세요.", strings.Join(names, ", ")))
	}
	return fingerprint, nil
}

// registeredWith 는 그 코드로 등록했고 지금 응답하는 노드의 기기 이름을 준다.
// 오프라인 노드는 초기화한 기기일 수 있어 넘어간다.
func (s *Service) registeredWith(ctx context.Context, fingerprint string) (names []string, ok bool, err error) {
	s.mu.Lock()
	fabric := s.fabric
	s.mu.Unlock()
	var paired []uint64
	err = callStore(ctx, func(ctx context.Context) (err error) {
		paired, err = s.registry.PairedNodes(ctx, fabric, fingerprint)
		return err
	})
	if err != nil {
		return nil, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, node := range paired {
		if s.fabric == fabric && s.nodes[node].Available && !s.forgetting(node) {
			_, names = s.nodeDevices(node)
			return names, true, nil
		}
	}
	return nil, false, nil
}

// fingerprint 는 같은 기기의 QR 코드와 숫자 코드에서 같다.
// 원문을 그대로 적지 않으려는 것일 뿐이다. 값이 짧아 모두 대입해 보면 PIN 을 알아낼 수 있다.
func (p PairingCode) fingerprint() string {
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%d:%d", p.ShortDiscriminator, p.PIN)))
}

func (s *Service) runCommission(c Commission, code, fingerprint string, expires time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), commissionTimeout)
	defer cancel()
	node, err := s.ctrl.Commission(ctx, code)
	if err != nil {
		slog.Warn("기기 등록 실패", "commission", c.ID, "err", strings.ReplaceAll(err.Error(), code, "[코드]"))
		failure, ok := errors.AsType[*CommissionError](err)
		if !ok {
			// 컨트롤러는 답을 주지 못해도 등록을 계속한다. 자리를 두면 lease 가 지난 뒤 CommissionLost 로 끝난다.
			return
		}
		c.Status, c.Message = CommissionFailed, commissionFailure(failure.Reason)
	} else {
		var names []string
		c.DeviceIDs, names = s.registered(node, fingerprint)
		c.Status = CommissionSucceeded
		c.Message = fmt.Sprintf("등록했습니다: %s. 부르기 쉬운 이름으로 바꿔 보세요.", strings.Join(names, ", "))
	}
	retryUntil(expires, s.saving(c))
}

// registered 는 갓 등록한 노드를 목록에 넣고 그 기기를 준다.
func (s *Service) registered(node Node, fingerprint string) (ids []DeviceID, names []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// 이벤트가 먼저 왔으면 그쪽이 더 새 값이다.
	if _, ok := s.nodes[node.ID]; !ok {
		s.putNode(node)
		s.refresh()
	}
	if fingerprint != "" {
		fabric := s.fabric
		s.addChore(chore{fabric: fabric, node: node.ID, do: func(ctx context.Context) error {
			return s.registry.SavePairing(ctx, fabric, node.ID, fingerprint)
		}})
	}
	return s.nodeDevices(node.ID)
}

// nodeDevices 는 mu 를 잡고 부른다.
func (s *Service) nodeDevices(node uint64) (ids []DeviceID, names []string) {
	for _, d := range s.devices {
		if d.NodeID == node {
			ids = append(ids, d.ID)
			names = append(names, d.Name)
		}
	}
	return ids, names
}

func commissionFailure(reason CommissionReason) string {
	if message, ok := commissionFailures[reason]; ok {
		return message
	}
	return commissionFailures[ReasonOther]
}

// sameAs 는 StartedAt 을 보지 않는다. 바뀌지 않는 값이고, 저장소를 거치면 정밀도가 달라진다.
func (c Commission) sameAs(o Commission) bool {
	return c.ID == o.ID && c.Status == o.Status && c.Message == o.Message && slices.Equal(c.DeviceIDs, o.DeviceIDs)
}

func (c Commission) clone() Commission {
	c.DeviceIDs = slices.Clone(c.DeviceIDs)
	return c
}
