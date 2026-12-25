// Package matterjs 는 matterjs-server 의 WebSocket API 로 home.Controller 를 구현한다.
// 프로토콜 실측 기록은 docs/research/02-matterjs-server.md 에 있다.
package matterjs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
)

const discoveryTimeoutSeconds = 120

// Client 는 matterjs-server 하나와의 연결이다. Run 이 도는 동안에만 명령을 보낼 수 있다.
type Client struct {
	url     string
	http    *http.Client // nil 이면 기본 클라이언트
	log     *slog.Logger
	session atomic.Pointer[session] // 노드 목록을 받은 연결. 없으면 nil
	retry   chan struct{}           // 재시도 대기를 끝낸다. 대기 중일 때만 받는다

	minBackoff, maxBackoff    time.Duration
	setupTimeout              time.Duration
	pingInterval, pingTimeout time.Duration
}

var _ home.Controller = (*Client)(nil)

// New 의 url 은 "ws://주소/ws" 나 "unix:///절대/경로.sock" 이다.
func New(url string, log *slog.Logger) (*Client, error) {
	var client *http.Client
	if socket, ok := strings.CutPrefix(url, "unix://"); ok {
		if !filepath.IsAbs(socket) {
			return nil, fmt.Errorf("컨트롤러 주소 %q: 유닉스 소켓은 unix:///절대/경로.sock 처럼 적어 주세요", url)
		}
		client = &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "unix", socket)
			},
		}}
		url = "ws://localhost/ws"
	}
	return &Client{
		http:         client,
		url:          url,
		log:          log,
		retry:        make(chan struct{}),
		minBackoff:   500 * time.Millisecond,
		maxBackoff:   10 * time.Second,
		setupTimeout: 30 * time.Second,
		pingInterval: 15 * time.Second,
		pingTimeout:  10 * time.Second,
	}, nil
}

// Run 은 ctx 가 끝날 때까지 돌아오지 않는다. h 는 모두 이 goroutine 에서 부른다.
func (c *Client) Run(ctx context.Context, h home.Handler) error {
	delay := c.minBackoff
	for {
		connected, err := c.serve(ctx, h)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if connected {
			delay = c.minBackoff
		}
		c.log.Warn("Matter 컨트롤러에 연결되어 있지 않다", "error", err, "retry_in", delay)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.retry:
		case <-time.After(delay):
		}
		delay = min(delay*2, c.maxBackoff)
	}
}

func (c *Client) Reconnect() {
	select {
	case c.retry <- struct{}{}:
	default: // 이미 접속했거나 접속하는 중이다
	}
}

func (c *Client) Invoke(ctx context.Context, node uint64, endpoint uint16, cluster uint32, command string, payload any) error {
	if payload == nil {
		payload = struct{}{}
	}
	_, err := c.call(ctx, "device_command", map[string]any{
		"node_id":      node,
		"endpoint_id":  endpoint,
		"cluster_id":   cluster,
		"command_name": command,
		"payload":      payload,
	})
	return err
}

func (c *Client) Write(ctx context.Context, node uint64, endpoint uint16, cluster, attribute uint32, value any) error {
	path := fmt.Sprintf("%d/%d/%d", endpoint, cluster, attribute)
	result, err := c.call(ctx, "write_attribute", map[string]any{
		"node_id":        node,
		"attribute_path": path,
		"value":          value,
	})
	if err != nil {
		return err
	}
	// 기기가 쓰기를 거부해도 서버는 성공으로 응답하고 이유를 Status 에 담는다.
	var writes []struct{ Status *int }
	if err := json.Unmarshal(result, &writes); err != nil {
		return fmt.Errorf("write_attribute 결과 해석: %w", err)
	}
	if len(writes) == 0 {
		return errors.New("write_attribute 결과가 비어 있다")
	}
	for _, w := range writes {
		if w.Status == nil {
			return errors.New("write_attribute 결과에 Status 가 없다")
		}
		if *w.Status != 0 {
			return fmt.Errorf("%w: %s 쓰기 (Matter 상태 %d)", home.ErrRejected, path, *w.Status)
		}
	}
	return nil
}

func (c *Client) ParseCode(ctx context.Context, code string) (home.PairingCode, error) {
	result, err := c.call(ctx, "parse_onboarding_payload", map[string]any{"code": code})
	if err != nil {
		return home.PairingCode{}, commissionError(err, code)
	}
	type payload struct {
		Discriminator      uint16 // 12비트
		ShortDiscriminator uint8  `json:"short_discriminator"`
		PIN                uint32 `json:"setup_pin_code"`
	}
	var parsed struct {
		payload
		Payloads []payload
	}
	// PIN 0 은 규격에 없다. 알 수 없는 응답으로 멀쩡한 기기를 거부하지 않는다. 오류에 PIN 이 섞일 수 있어 원문을 잇지 않는다.
	malformed := errors.New("parse_onboarding_payload 결과를 읽을 수 없다")
	if json.Unmarshal(result, &parsed) != nil {
		return home.PairingCode{}, malformed
	}
	pairing := home.PairingCode{ShortDiscriminator: parsed.ShortDiscriminator, PIN: parsed.PIN}
	if len(parsed.Payloads) == 1 {
		pairing = home.PairingCode{ShortDiscriminator: uint8(parsed.Payloads[0].Discriminator >> 8), PIN: parsed.Payloads[0].PIN}
	}
	if pairing.PIN == 0 {
		return home.PairingCode{}, malformed
	}
	return pairing, nil
}

func (c *Client) Commission(ctx context.Context, code string) (home.Node, error) {
	result, err := c.call(ctx, "commission_with_code", map[string]any{
		"code":                code,
		"network_only":        true,
		"discovery_timeout_s": discoveryTimeoutSeconds,
	})
	if err != nil {
		return home.Node{}, commissionError(err, code)
	}
	var node home.Node
	if err := json.Unmarshal(result, &node); err != nil {
		return home.Node{}, fmt.Errorf("commission_with_code 결과 해석: %w", err)
	}
	return node, nil
}

func (c *Client) Remove(ctx context.Context, node uint64) error {
	_, err := c.call(ctx, "remove_node", map[string]any{"node_id": node})
	return err
}

func (c *Client) Node(ctx context.Context, node uint64) (home.Node, error) {
	result, err := c.call(ctx, "get_node", map[string]any{"node_id": node})
	if err != nil {
		return home.Node{}, err
	}
	var n home.Node
	if err := json.Unmarshal(result, &n); err != nil {
		return home.Node{}, fmt.Errorf("get_node 결과 해석: %w", err)
	}
	return n, nil
}

func (c *Client) call(ctx context.Context, command string, args any) (json.RawMessage, error) {
	s := c.session.Load()
	if s == nil {
		return nil, home.ErrControllerDown
	}
	return s.call(ctx, command, args)
}

// commissionError 는 서버가 거절한 이유를 *home.CommissionError 로 바꾼다. 다른 오류는 그대로 둔다.
func commissionError(err error, code string) error {
	var failure *serverError
	if !errors.As(err, &failure) {
		return err
	}
	return &home.CommissionError{Reason: failure.commissionReason(), Detail: redactCode(failure.Error(), code)}
}

// redactCode 는 서버가 오류 설명에 되돌려준 페어링 코드를 지운다.
// 서버가 구분 기호나 "MT:" 를 떼고 적을 수 있어 그 형태도 지운다.
func redactCode(detail, code string) string {
	code = strings.TrimSpace(code)
	for _, form := range []string{
		code,
		strings.NewReplacer("-", "", " ", "").Replace(code),
		strings.TrimPrefix(code, "MT:"),
	} {
		if form != "" {
			detail = strings.ReplaceAll(detail, form, "<코드>")
		}
	}
	return detail
}
