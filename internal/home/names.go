package home

import (
	"fmt"
	"strings"

	"golang.org/x/text/unicode/norm"
)

var kindNames = map[Kind]string{
	KindLight:             "조명",
	KindPlug:              "플러그",
	KindLock:              "도어락",
	KindThermostat:        "온도조절기",
	KindContactSensor:     "문 열림 센서",
	KindTemperatureSensor: "온도 센서",
	KindHumiditySensor:    "습도 센서",
	KindOther:             "기기",
}

// nameKey 가 같으면 같은 이름이다.
func nameKey(name string) string {
	return norm.NFC.String(strings.ToLower(strings.Join(strings.Fields(name), "")))
}

// defaultName 의 shared 는 같은 노드에 기기가 더 있다는 뜻이다.
func defaultName(n Node, kind Kind, shared bool) string {
	for _, attribute := range []uint32{5, 3} { // NodeLabel, ProductName
		v := value[string](n, 0, clusterBasicInfo, attribute)
		if v == nil || strings.TrimSpace(*v) == "" {
			continue
		}
		name := strings.TrimSpace(*v)
		if shared {
			name += " " + kindNames[kind]
		}
		return name
	}
	return kindNames[kind]
}

// assignNames 는 devices 의 기본 이름을 저장된 이름으로 바꾸고 모두 유일하게 만든다.
// 사용자가 정한 이름이 기본 이름 때문에 밀리지 않도록 저장된 이름부터 차지한다.
func assignNames(devices []Device, labels map[DeviceID]string) {
	used := map[string]bool{}
	for _, d := range devices {
		used[nameKey(string(d.ID))] = true // Find 가 ID 도 받으므로 남의 ID 는 이름이 될 수 없다
	}
	claim := func(d *Device, base string) {
		d.Name = base
		for i := 2; used[nameKey(d.Name)]; i++ {
			d.Name = fmt.Sprintf("%s %d", base, i)
		}
		used[nameKey(d.Name)] = true
	}
	for i := range devices {
		if label := labels[devices[i].ID]; label != "" {
			claim(&devices[i], label)
		}
	}
	for i := range devices {
		if labels[devices[i].ID] == "" {
			claim(&devices[i], devices[i].Name)
		}
	}
}
