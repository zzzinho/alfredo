package home

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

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

// deviceIDShape 에 맞는 이름은 쓰지 않는다. Find 가 ID 도 받으므로 나중에 그 ID 의 기기가 생기면 겹친다.
var deviceIDShape = regexp.MustCompile(`^\d+-\d+$`)

// maxName 은 이름의 글자 수다. 기기가 알려 주는 이름은 길이를 믿을 수 없고, 저장소의 색인에는 긴 값이 들어가지 않는다.
const maxName = 100

// cleanName 은 눈에 보이지 않는 이름이면 빈 문자열을 준다.
func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), r == '\u200b', r == '\u2060', r == '\ufeff': // 뒤의 셋은 폭 없는 공백
			return -1
		}
		return r
	}, name)
	// 이모지를 잇는 ZWJ 같은 형식 문자는 남기되, 그것만으로는 이름이 되지 않는다.
	if !strings.ContainsFunc(name, func(r rune) bool { return r != ' ' && !unicode.Is(unicode.Cf, r) }) {
		return ""
	}
	return norm.NFC.String(strings.TrimSpace(name))
}

// NameKey 가 같으면 같은 이름이다.
func NameKey(name string) string {
	return norm.NFC.String(strings.ToLower(strings.Join(strings.Fields(cleanName(name)), "")))
}

// defaultName 의 shared 는 같은 노드에 기기가 더 있다는 뜻이다.
func defaultName(n Node, kind Kind, shared bool) string {
	for _, attribute := range []uint32{5, 3} { // NodeLabel, ProductName
		v := value[string](n, 0, clusterBasicInfo, attribute)
		if v == nil {
			continue
		}
		name := cleanName(*v)
		if r := []rune(name); len(r) > maxName {
			name = cleanName(string(r[:maxName]))
		}
		if name == "" {
			continue
		}
		if deviceIDShape.MatchString(NameKey(name)) {
			return kindNames[kind] + " " + name
		}
		if shared {
			name += " " + kindNames[kind]
		}
		return name
	}
	return kindNames[kind]
}

// UnusedName 은 base 가 쓰이고 있으면 번호를 붙인다. used 의 키는 NameKey 다.
func UnusedName(base string, used map[string]bool) string {
	name := base
	for i := 2; used[NameKey(name)]; i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	return name
}
