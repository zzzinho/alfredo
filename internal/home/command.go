package home

import (
	"context"
	"fmt"
	"math"
	"slices"
)

// request 는 컨트롤러로 보낼 준비가 끝난 조작이다.
type request func(ctx context.Context, ctrl Controller) error

// Execute 는 기기가 명령을 받아들이면 돌아온다. 새 상태는 구독으로 온다.
func (s *Service) Execute(ctx context.Context, id DeviceID, cmd Command) error {
	send, err := s.prepare(id, cmd)
	if err != nil {
		return err
	}
	return send(ctx, s.ctrl)
}

func (s *Service) prepare(id DeviceID, cmd Command) (request, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.status.Connected {
		return nil, ErrControllerDown
	}
	i := slices.IndexFunc(s.devices, func(d Device) bool { return d.ID == id })
	if i < 0 {
		return nil, ErrNotFound
	}
	d := s.devices[i]
	// 꺼진 기기에 보낸 명령은 컨트롤러에 남았다가 기기가 돌아오면 실행된다.
	if !d.Online {
		return nil, ErrOffline
	}
	j := slices.IndexFunc(d.Actions, func(a ActionSpec) bool { return a.Name == cmd.Action })
	if j < 0 {
		return nil, ErrUnsupported
	}
	if err := d.Actions[j].check(cmd); err != nil {
		return nil, err
	}
	endpoints := deviceEndpoints(s.nodes[d.NodeID])
	k := slices.IndexFunc(endpoints, func(e endpoint) bool { return e.deviceID() == id })
	return endpoints[k].request(cmd), nil
}

func (a ActionSpec) check(cmd Command) error {
	if a.Min != nil {
		// NaN 도 걸리도록 "범위 안" 을 부정한다.
		if v := cmd.Value; v == nil || !(*v >= *a.Min && *v <= *a.Max) {
			return fmt.Errorf("%w. %g~%g%s 사이의 값을 넣어 주세요", ErrInvalid, *a.Min, *a.Max, a.Unit)
		}
	}
	if a.Name == ActionSetColor {
		if c := cmd.Color; c == nil || c.Hue < 0 || c.Hue > 360 || c.Saturation < 0 || c.Saturation > 100 {
			return fmt.Errorf("%w. 색조는 0~360, 채도는 0~100 사이로 넣어 주세요", ErrInvalid)
		}
	}
	return nil
}

// request 는 check 를 통과한 cmd 를 cluster 명령으로 바꾼다.
func (e endpoint) request(cmd Command) request {
	invoke := func(cluster uint32, command string, payload map[string]any) request {
		return func(ctx context.Context, ctrl Controller) error {
			return ctrl.Invoke(ctx, e.node.ID, e.id, cluster, command, payload)
		}
	}
	// 옵션 비트 0(ExecuteIfOff)이 없으면 꺼진 조명은 색 명령을 받고도 조용히 무시한다.
	move := func(command string, payload map[string]any) request {
		payload["transitionTime"] = 0
		payload["optionsMask"] = 1
		payload["optionsOverride"] = 1
		return invoke(clusterColor, command, payload)
	}
	switch cmd.Action {
	case ActionOn:
		return invoke(clusterOnOff, "On", map[string]any{})
	case ActionOff:
		return invoke(clusterOnOff, "Off", map[string]any{})
	case ActionToggle:
		return invoke(clusterOnOff, "Toggle", map[string]any{})
	case ActionSetBrightness:
		return invoke(clusterLevel, "MoveToLevelWithOnOff", map[string]any{
			"level": e.percentToLevel(*cmd.Value), "transitionTime": 0, "optionsMask": 0, "optionsOverride": 0,
		})
	case ActionSetColorTemp:
		return move("MoveToColorTemperature", map[string]any{"colorTemperatureMireds": e.kelvinToMireds(*cmd.Value)})
	case ActionSetColor:
		return move("MoveToHueAndSaturation", map[string]any{
			"hue": rescale(float64(cmd.Color.Hue), 360, 254), "saturation": rescale(float64(cmd.Color.Saturation), 100, 254),
		})
	case ActionSetHeatingTarget:
		target := int(math.Round(*cmd.Value * 100))
		return func(ctx context.Context, ctrl Controller) error {
			return ctrl.Write(ctx, e.node.ID, e.id, clusterThermostat, attrHeatingTarget, target)
		}
	}
	panic("home: 명령을 만들 수 없는 조작 " + string(cmd.Action))
}
