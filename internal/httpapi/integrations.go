package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zzzinho/alfredo/internal/home"
)

// 도구마다 기다리는 시간이 다르다(iPhone 단축어는 60초). 서버가 먼저 실패를 알려 준다.
const integrationTimeout = 5 * time.Second

var koreanActions = map[string]home.Action{
	"켜기": home.ActionOn,
	"끄기": home.ActionOff,
	"전환": home.ActionToggle,
}

func (s *server) integrationDevices(w http.ResponseWriter, _ *http.Request) error {
	names := []string{}
	for _, d := range s.home.Snapshot().Devices {
		if len(d.Actions) > 0 {
			names = append(names, d.Name)
		}
	}
	return writeJSON(w, http.StatusOK, map[string]any{"devices": names})
}

func (s *server) integrationCommand(w http.ResponseWriter, r *http.Request) (err error) {
	var body struct {
		Device string      `json:"device"`
		Action string      `json:"action"`
		Value  looseNumber `json:"value"`
	}
	var cmd home.Command
	var d home.Device
	defer func() { logCommand(r, d, body.Device, cmd, err) }()
	if err := readJSON(w, r, &body); err != nil {
		return err
	}
	action := strings.TrimSpace(body.Action)
	cmd = home.Command{Action: home.Action(action), Value: body.Value.number}
	if a, ok := koreanActions[action]; ok {
		cmd.Action = a
	}
	// 본문을 천천히 보내는 사이에 토큰이 지워졌을 수 있다.
	exists, err := s.tokens.Exists(r.Context(), requestTokenInfo(r).ID)
	if err != nil {
		return err
	}
	if !exists {
		return errBadToken
	}
	d, err = s.findForIntegration(r.Context(), body.Device)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(r.Context(), integrationTimeout)
	defer cancel()
	if err := s.home.Execute(ctx, d.ID, cmd); err != nil {
		return err
	}
	writeSentence(w, r, http.StatusOK, d.Name+" "+commandSentence(cmd))
	return nil
}

func (s *server) integrationState(w http.ResponseWriter, r *http.Request) error {
	d, err := s.findForIntegration(r.Context(), r.URL.Query().Get("device"))
	if err != nil {
		return err
	}
	writeSentence(w, r, http.StatusOK, d.Name+" "+stateSentence(d))
	return nil
}

// findForIntegration 은 컨트롤러가 끊긴 것을 기기가 없거나 꺼진 것으로 말하지 않게 한다.
func (s *server) findForIntegration(ctx context.Context, nameOrID string) (home.Device, error) {
	if !s.home.Snapshot().Controller.Connected {
		return home.Device{}, home.ErrControllerDown
	}
	return s.home.Find(ctx, nameOrID)
}

// looseNumber 는 숫자와 숫자 문자열을 받는다. 입력 칸이 있는 도구는 비워 둔 칸을 빈 문자열로 보낸다.
type looseNumber struct{ number *float64 }

func (v *looseNumber) UnmarshalJSON(b []byte) error {
	text := string(b)
	if bytes.HasPrefix(b, []byte(`"`)) {
		if err := json.Unmarshal(b, &text); err != nil {
			return err
		}
		text = strings.TrimSpace(text)
	}
	if text == "" || text == "null" {
		return nil
	}
	n, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return errors.New("숫자가 아닙니다")
	}
	v.number = &n
	return nil
}

func writeSentence(w http.ResponseWriter, r *http.Request, status int, message string) {
	if !wantsText(r) {
		writeJSON(w, status, result{OK: status < 400, Message: message})
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	io.WriteString(w, message)
}

// wantsText 는 Accept 에 text/plain 이 application/json 보다 먼저 적혔는지 본다.
func wantsText(r *http.Request) bool {
	for part := range strings.SplitSeq(strings.Join(r.Header.Values("Accept"), ","), ",") {
		switch t, _, _ := mime.ParseMediaType(part); t {
		case "text/plain":
			return true
		case "application/json":
			return false
		}
	}
	return false
}

func commandSentence(cmd home.Command) string {
	switch cmd.Action {
	case home.ActionOn:
		return "켰습니다"
	case home.ActionOff:
		return "껐습니다"
	case home.ActionToggle:
		return "전환했습니다"
	}
	if cmd.Value != nil {
		n := formatNumber(*cmd.Value)
		switch cmd.Action {
		case home.ActionSetBrightness:
			return "밝기를 " + n + "%로 바꿨습니다"
		case home.ActionSetColorTemp:
			return "색온도를 " + n + "K로 바꿨습니다"
		case home.ActionSetHeatingTarget:
			return "목표 온도를 " + n + "도로 바꿨습니다"
		}
	}
	return "명령을 실행했습니다"
}

func stateSentence(d home.Device) string {
	if !d.Online {
		return "오프라인, 전원이 꺼져 있거나 연결이 끊겼습니다"
	}
	st := d.State
	var parts []string
	if st.On != nil {
		if *st.On {
			parts = append(parts, "켜짐")
		} else {
			parts = append(parts, "꺼짐")
		}
	}
	if st.Brightness != nil {
		parts = append(parts, "밝기 "+strconv.Itoa(*st.Brightness)+"%")
	}
	if st.ColorTemp != nil {
		parts = append(parts, "색온도 "+strconv.Itoa(*st.ColorTemp)+"K")
	}
	if st.Color != nil {
		parts = append(parts, "색상 "+strconv.Itoa(st.Color.Hue)+"도", "채도 "+strconv.Itoa(st.Color.Saturation)+"%")
	}
	switch st.Lock {
	case "locked":
		parts = append(parts, "잠김")
	case "unlocked":
		parts = append(parts, "잠금 풀림")
	}
	switch st.Contact {
	case "open":
		parts = append(parts, "열림")
	case "closed":
		parts = append(parts, "닫힘")
	}
	if st.HeatingTarget != nil {
		parts = append(parts, "목표 온도 "+formatNumber(*st.HeatingTarget)+"도")
	}
	if st.Temperature != nil {
		parts = append(parts, "온도 "+formatNumber(*st.Temperature)+"도")
	}
	if st.Humidity != nil {
		parts = append(parts, "습도 "+formatNumber(*st.Humidity)+"%")
	}
	if len(parts) == 0 {
		return "상태를 알 수 없습니다"
	}
	return strings.Join(parts, ", ")
}

// formatNumber 는 소수 첫째 자리까지만 쓴다.
func formatNumber(n float64) string {
	return strconv.FormatFloat(math.Round(n*10)/10, 'f', -1, 64)
}
