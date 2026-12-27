package home

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

const (
	clusterOnOff       uint32 = 6
	clusterLevel       uint32 = 8
	clusterDescriptor  uint32 = 29
	clusterBasicInfo   uint32 = 40
	clusterBoolean     uint32 = 69
	clusterDoorLock    uint32 = 257
	clusterThermostat  uint32 = 513
	clusterColor       uint32 = 768
	clusterTemperature uint32 = 1026
	clusterHumidity    uint32 = 1029

	attrFeatureMap uint32 = 65532

	attrLevelMin            uint32 = 2
	attrLevelMax            uint32 = 3
	attrHeatingTarget       uint32 = 18
	attrColorMireds         uint32 = 7
	attrColorMode           uint32 = 8
	attrColorCapabilities   uint32 = 16394
	attrColorMiredsMin      uint32 = 16395
	attrColorMiredsMax      uint32 = 16396
	featureHeating          uint32 = 1 << 0
	featureHueSaturation    uint32 = 1 << 0
	featureColorTemperature uint32 = 1 << 4
)

// stateClusters 중 하나라도 있는 endpoint 만 기기로 보여 준다.
var stateClusters = []uint32{
	clusterOnOff, clusterLevel, clusterBoolean, clusterDoorLock,
	clusterThermostat, clusterColor, clusterTemperature, clusterHumidity,
}

var kindByDeviceType = map[uint32]Kind{
	10:  KindLock,
	21:  KindContactSensor,
	256: KindLight, 257: KindLight, 268: KindLight, 269: KindLight,
	266: KindPlug, 267: KindPlug,
	769: KindThermostat,
	770: KindTemperatureSensor,
	775: KindHumiditySensor,
}

// endpoint 는 노드 하나의 attribute 중 한 endpoint 의 것을 읽는다.
type endpoint struct {
	node     Node
	id       uint16
	clusters map[uint32]bool
}

func (e endpoint) deviceID() DeviceID {
	return DeviceID(fmt.Sprintf("%d-%d", e.node.ID, e.id))
}

// node 는 ID 의 노드 번호다. 모양이 다르면 0 이다.
func (id DeviceID) node() uint64 {
	number, _, _ := strings.Cut(string(id), "-")
	node, _ := strconv.ParseUint(number, 10, 64)
	return node
}

// value 는 attribute 가 없거나 null 이거나 다른 형식이면 nil 이다.
func value[T any](n Node, endpoint uint16, cluster, attribute uint32) *T {
	var v *T
	raw := n.Attributes[fmt.Sprintf("%d/%d/%d", endpoint, cluster, attribute)]
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return v
}

func (e endpoint) number(cluster, attribute uint32) *float64 {
	return value[float64](e.node, e.id, cluster, attribute)
}

func (e endpoint) numberOr(cluster, attribute uint32, fallback float64) float64 {
	if v := e.number(cluster, attribute); v != nil {
		return *v
	}
	return fallback
}

// deviceEndpoints 는 노드에서 기기로 보여 줄 endpoint 를 번호순으로 고른다.
// 보여 줄 것이 없어도 사용자가 노드를 지울 수 있게 하나는 돌려준다.
func deviceEndpoints(n Node) []endpoint {
	byID := map[uint16]endpoint{}
	for path := range n.Attributes {
		ep, rest, _ := strings.Cut(path, "/")
		cl, _, _ := strings.Cut(rest, "/")
		id, err1 := strconv.ParseUint(ep, 10, 16)
		cluster, err2 := strconv.ParseUint(cl, 10, 32)
		if err1 != nil || err2 != nil || id == 0 {
			continue
		}
		e, ok := byID[uint16(id)]
		if !ok {
			e = endpoint{node: n, id: uint16(id), clusters: map[uint32]bool{}}
			byID[e.id] = e
		}
		e.clusters[uint32(cluster)] = true
	}
	var all, known []endpoint
	for _, e := range byID {
		all = append(all, e)
		if slices.ContainsFunc(stateClusters, func(c uint32) bool { return e.clusters[c] }) {
			known = append(known, e)
		}
	}
	byNumber := func(a, b endpoint) int { return int(a.id) - int(b.id) }
	if len(known) > 0 {
		slices.SortFunc(known, byNumber)
		return known
	}
	if len(all) > 0 {
		return []endpoint{slices.MinFunc(all, byNumber)}
	}
	return []endpoint{{node: n, id: 1}}
}

// lacksDevice 는 다 읽은 노드에 그 기기가 없는지다. endpoint 목록(PartsList)을 아직 읽지 않은 노드로는 모른다.
func lacksDevice(n Node, id DeviceID) bool {
	parts := value[[]uint16](n, 0, clusterDescriptor, 3)
	return parts != nil &&
		!slices.ContainsFunc(*parts, func(ep uint16) bool { return endpoint{node: n, id: ep}.deviceID() == id }) &&
		!slices.ContainsFunc(deviceEndpoints(n), func(e endpoint) bool { return e.deviceID() == id })
}

// device 는 이름을 뺀 기기다.
func (e endpoint) device(connected bool) Device {
	d := Device{
		ID:      e.deviceID(),
		NodeID:  e.node.ID,
		Kind:    e.kind(),
		Online:  connected && e.node.Available,
		State:   e.state(),
		Actions: e.actions(),
	}
	if v := value[string](e.node, 0, clusterBasicInfo, 1); v != nil {
		d.Vendor = *v
	}
	if v := value[string](e.node, 0, clusterBasicInfo, 3); v != nil {
		d.Product = *v
	}
	return d
}

// described 는 이름을 정할 만큼 읽었는지다. 컨트롤러는 노드를 읽는 동안 attribute 가 빈 노드를 준다.
func (e endpoint) described() bool {
	_, product := e.node.Attributes[fmt.Sprintf("0/%d/3", clusterBasicInfo)]
	_, types := e.node.Attributes[fmt.Sprintf("%d/%d/0", e.id, clusterDescriptor)]
	return product && types
}

func (e endpoint) kind() Kind {
	types := value[[]struct {
		Type uint32 `json:"0"`
	}](e.node, e.id, clusterDescriptor, 0)
	if types != nil {
		for _, t := range *types {
			if k, ok := kindByDeviceType[t.Type]; ok {
				return k
			}
		}
	}
	return KindOther
}

func (e endpoint) state() State {
	s := State{
		On:          value[bool](e.node, e.id, clusterOnOff, 0),
		Temperature: hundredths(e.number(clusterThermostat, 0)),
		Humidity:    hundredths(e.number(clusterHumidity, 0)),
	}
	if t := e.number(clusterTemperature, 0); t != nil {
		s.Temperature = hundredths(t)
	}
	if level := e.number(clusterLevel, 0); level != nil {
		s.Brightness = new(e.levelToPercent(*level))
	}
	mireds := e.number(clusterColor, attrColorMireds)
	if e.usesColorTemp() && mireds != nil && *mireds > 0 {
		s.ColorTemp = new(reciprocal(*mireds))
	}
	hue, sat := e.number(clusterColor, 0), e.number(clusterColor, 1)
	if e.hasColor() && !e.usesColorTemp() && hue != nil && sat != nil {
		s.Color = &Color{Hue: rescale(*hue, 254, 360), Saturation: rescale(*sat, 254, 100)}
	}
	if e.hasHeating() {
		s.HeatingTarget = hundredths(e.number(clusterThermostat, attrHeatingTarget))
	}
	if lock := e.number(clusterDoorLock, 0); lock != nil {
		switch *lock {
		case 1:
			s.Lock = "locked"
		case 0, 2, 3: // 0 은 "완전히 잠기지 않음", 3 은 래치까지 풀림
			s.Lock = "unlocked"
		}
	}
	if closed := value[bool](e.node, e.id, clusterBoolean, 0); closed != nil {
		s.Contact = "open"
		if *closed {
			s.Contact = "closed"
		}
	}
	return s
}

func (e endpoint) actions() []ActionSpec {
	specs := []ActionSpec{}
	if e.clusters[clusterDoorLock] {
		return specs // 도어락은 상태만 보여 준다
	}
	if e.clusters[clusterOnOff] {
		specs = append(specs, ActionSpec{Name: ActionOn}, ActionSpec{Name: ActionOff}, ActionSpec{Name: ActionToggle})
	}
	if e.clusters[clusterLevel] {
		specs = append(specs, rangeSpec(ActionSetBrightness, 1, 100, 1, "%"))
	}
	if e.hasColorTemp() {
		lo, hi := e.miredRange()
		specs = append(specs, rangeSpec(ActionSetColorTemp, float64(reciprocal(hi)), float64(reciprocal(lo)), 1, "K"))
	}
	if e.hasColor() {
		specs = append(specs, ActionSpec{Name: ActionSetColor})
	}
	if e.hasHeating() {
		lo, hi := e.heatingRange()
		specs = append(specs, rangeSpec(ActionSetHeatingTarget, lo/100, hi/100, 0.5, "°C"))
	}
	return specs
}

func rangeSpec(name Action, lo, hi, step float64, unit string) ActionSpec {
	return ActionSpec{Name: name, Min: &lo, Max: &hi, Step: &step, Unit: unit}
}

func (e endpoint) hasColor() bool     { return e.colorFeatures()&featureHueSaturation != 0 }
func (e endpoint) hasColorTemp() bool { return e.colorFeatures()&featureColorTemperature != 0 }

// usesColorTemp 는 지금 색이 아니라 색온도로 빛나는지다. 쓰지 않는 쪽의 attribute 에는 예전 값이 남아 있다.
func (e endpoint) usesColorTemp() bool {
	const colorTemperatureMode = 2
	return e.hasColorTemp() && (!e.hasColor() || e.numberOr(clusterColor, attrColorMode, colorTemperatureMode) == colorTemperatureMode)
}

// colorFeatures 의 두 attribute 는 비트 뜻이 같다.
func (e endpoint) colorFeatures() uint32 {
	return uint32(e.numberOr(clusterColor, attrFeatureMap, e.numberOr(clusterColor, attrColorCapabilities, 0)))
}

func (e endpoint) hasHeating() bool {
	if features := e.number(clusterThermostat, attrFeatureMap); features != nil {
		return uint32(*features)&featureHeating != 0
	}
	return e.number(clusterThermostat, attrHeatingTarget) != nil
}

// levelRange 의 아래쪽은 1 이상이다. MoveToLevelWithOnOff 에 0 을 주면 꺼진다.
func (e endpoint) levelRange() (lo, hi float64) {
	lo = max(1, e.numberOr(clusterLevel, attrLevelMin, 1))
	hi = min(254, e.numberOr(clusterLevel, attrLevelMax, 254))
	if lo >= hi {
		return 1, 254
	}
	return lo, hi
}

func (e endpoint) levelToPercent(level float64) int {
	lo, hi := e.levelRange()
	level = min(max(level, lo), hi)
	return int(math.Round(1 + (level-lo)*99/(hi-lo)))
}

func (e endpoint) percentToLevel(percent float64) int {
	lo, hi := e.levelRange()
	return int(math.Round(lo + (percent-1)*(hi-lo)/99))
}

// miredRange 는 기기가 범위를 모르면(규격 기본값 0~65279) 흔한 전구의 범위를 쓴다.
func (e endpoint) miredRange() (lo, hi float64) {
	lo = e.numberOr(clusterColor, attrColorMiredsMin, 0)
	hi = e.numberOr(clusterColor, attrColorMiredsMax, 0)
	if lo < 1 || hi > 1000 || lo >= hi {
		return 153, 500
	}
	return lo, hi
}

func (e endpoint) kelvinToMireds(kelvin float64) int {
	lo, hi := e.miredRange()
	return int(min(max(math.Round(1e6/kelvin), lo), hi))
}

// heatingRange 는 사용자가 정한 한계, 기기의 절대 한계, 규격 기본값 순으로 고른다. 0.01도 단위다.
func (e endpoint) heatingRange() (lo, hi float64) {
	lo = e.numberOr(clusterThermostat, 21, e.numberOr(clusterThermostat, 3, 700))
	hi = e.numberOr(clusterThermostat, 22, e.numberOr(clusterThermostat, 4, 3000))
	if lo >= hi {
		return 700, 3000
	}
	return lo, hi
}

// reciprocal 은 mired 와 켈빈을 서로 바꾼다.
func reciprocal(v float64) int { return int(math.Round(1e6 / v)) }

func rescale(v, from, to float64) int { return int(math.Round(min(max(v, 0), from) * to / from)) }

func hundredths(v *float64) *float64 {
	if v == nil {
		return nil
	}
	return new(*v / 100)
}

func (d Device) clone() Device {
	s := &d.State
	s.On, s.Brightness, s.ColorTemp, s.Color = clonePtr(s.On), clonePtr(s.Brightness), clonePtr(s.ColorTemp), clonePtr(s.Color)
	s.HeatingTarget, s.Temperature, s.Humidity = clonePtr(s.HeatingTarget), clonePtr(s.Temperature), clonePtr(s.Humidity)
	d.Actions = slices.Clone(d.Actions)
	for i := range d.Actions {
		a := &d.Actions[i]
		a.Min, a.Max, a.Step = clonePtr(a.Min), clonePtr(a.Max), clonePtr(a.Step)
	}
	return d
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	return new(*p)
}
