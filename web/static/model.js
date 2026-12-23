// 기기 상태를 사람이 읽는 말과 색으로 바꾼다. DOM 과 통신은 모른다.

export const KINDS = {
  light: { label: '조명', order: 0 },
  plug: { label: '플러그', order: 1 },
  other: { label: '기기', order: 2 },
  thermostat: { label: '온도조절기', order: 3 },
  lock: { label: '도어락', order: 4 },
  contact_sensor: { label: '문 열림 센서', order: 5 },
  temperature_sensor: { label: '온도 센서', order: 6 },
  humidity_sensor: { label: '습도 센서', order: 7 },
};

export const kindOf = (device) => KINDS[device.kind] ?? KINDS.other;

export const byKindThenName = (a, b) =>
  kindOf(a).order - kindOf(b).order || a.name.localeCompare(b.name, 'ko', { numeric: true });

export const findAction = (device, name) => device.actions?.find((a) => a.name === name);

// 켜짐 상태를 next 로 바꾸는 조작 이름. 없으면 undefined.
export function switchAction(device, next) {
  return (findAction(device, next ? 'on' : 'off') ?? findAction(device, 'toggle'))?.name;
}
export const canSwitch = (device) => ['on', 'off', 'toggle'].some((name) => findAction(device, name));

export const degrees = (v) => `${v.toFixed(1)}°`;

// 값 하나를 읽는 말. 센서 칸의 큰 글자와 문장이 같은 표를 쓴다.
const FIELDS = [
  ['lock', (v) => (v === 'locked' ? '잠김' : v === 'unlocked' ? '잠금 해제' : null)],
  ['contact', (v) => (v === 'open' ? '열림' : v === 'closed' ? '닫힘' : null)],
  ['temperature', degrees],
  ['humidity', (v) => `${Math.round(v)}%`],
  ['on', (v) => (v ? '켜짐' : '꺼짐')],
];

export function reading(state) {
  for (const [field, text] of FIELDS) {
    if (state[field] != null && text(state[field])) return text(state[field]);
  }
  return '값 없음';
}

export function describe(device, state) {
  if (!device.online) return '연결 끊김';
  const parts = [];
  if (state.on != null) parts.push(state.on ? '켜짐' : '꺼짐');
  if (state.on !== false && state.brightness != null) parts.push(`밝기 ${state.brightness}%`);
  if (state.heating_target != null) parts.push(`목표 ${degrees(state.heating_target)}`);
  if (state.temperature != null) parts.push(`현재 ${degrees(state.temperature)}`);
  if (state.humidity != null) parts.push(`습도 ${Math.round(state.humidity)}%`);
  if (state.lock) parts.push(reading({ lock: state.lock }));
  if (state.contact) parts.push(reading({ contact: state.contact }));
  return parts.join(', ') || '상태 모름';
}

// 문이 열렸거나 잠기지 않았다. 색만이 아니라 글자와 그림도 함께 바뀐다.
export const isOpen = (state) => state.lock === 'unlocked' || state.contact === 'open';

export function summarize(entries) {
  const online = entries.filter(({ device }) => device.online);
  const lights = online.filter(({ device }) => device.kind === 'light');
  const lit = lights.filter(({ state }) => state.on).length;
  const doors = online.filter(({ state }) => state.lock || state.contact);
  const open = doors.filter(({ state }) => isOpen(state));
  const lines = [];
  if (entries.length && !online.length) return ['연결된 기기 없음'];
  if (lights.length) lines.push(lit ? `조명 ${lit}개 켜짐` : '조명 모두 꺼짐');
  if (open.length === 1) lines.push(`${open[0].device.name} ${reading(open[0].state)}`);
  else if (open.length) lines.push(`${open[0].device.name} 외 ${open.length - 1}곳 열림`);
  else if (doors.length) lines.push('문 모두 닫힘');
  return lines;
}

const TEMPERATURES = [
  [2000, [255, 176, 88]],
  [2700, [255, 200, 112]],
  [4000, [255, 228, 180]],
  [5000, [255, 243, 224]],
  [6500, [226, 238, 255]],
];

export function kelvinColor(kelvin) {
  const k = Math.min(6500, Math.max(2000, kelvin));
  const i = Math.max(1, TEMPERATURES.findIndex(([at]) => k <= at));
  const [k0, c0] = TEMPERATURES[i - 1];
  const [k1, c1] = TEMPERATURES[i];
  const t = (k - k0) / (k1 - k0);
  return `rgb(${c0.map((c, n) => Math.round(c + (c1[n] - c) * t)).join(' ')})`;
}

// 화면의 조명색은 늘 어두운 글자가 읽힐 만큼 밝다.
export const hueColor = ({ hue, saturation }) => `hsl(${hue} 100% ${97 - saturation * 0.2}%)`;

export function lampColor(state) {
  if (state.color) return hueColor(state.color);
  return kelvinColor(state.color_temp ?? 2700);
}

const HUES = ['빨강', '주황', '노랑', '연두', '초록', '청록', '하늘', '파랑', '보라', '자주', '분홍', '다홍'];
export const hueName = (hue) => HUES[Math.round(hue / 30) % 12];

export const clamp = (v, min, max) => Math.min(max, Math.max(min, v));

// 0.1 + 0.2 같은 오차가 화면이나 요청에 나가지 않게 한다.
export const snap = (v, step) => Number((Math.round(v / step) * step).toFixed(2));

// 숫자 코드는 붙임표와 공백을 넣어 적는 경우가 많다. 잘못된 코드면 null.
export function parsePairingCode(text) {
  const compact = text.trim().replace(/\s+/g, '');
  if (/^MT:[0-9A-Z.-]{8,}$/i.test(compact)) return compact.toUpperCase();
  const digits = compact.replaceAll('-', '');
  return /^(\d{11}|\d{21})$/.test(digits) ? digits : null;
}

const shellQuote = (text) => `'${text.replaceAll("'", `'\\''`)}'`;

// 바로 붙여 넣어 실행하는 curl 예시. 켜고 끌 수 있는 기기가 없으면 자리 표시 이름을 쓴다.
export function curlExamples({ origin, token, devices }) {
  const switchable = devices.filter((d) => switchAction(d, true)).sort(byKindThenName);
  const target = switchable.find((d) => d.online) ?? switchable[0];
  const device = target?.name ?? '거실 조명';
  const action = target ? switchAction(target, true) : 'on';
  const auth = `  -H ${shellQuote(`Authorization: Bearer ${token ?? '내토큰'}`)}`;
  return {
    command: [
      `curl ${shellQuote(`${origin}/api/integrations/command`)}`,
      auth,
      `  -H 'Content-Type: application/json'`,
      `  -d ${shellQuote(JSON.stringify({ device, action }))}`,
    ].join(' \\\n'),
    state: [
      `curl -G ${shellQuote(`${origin}/api/integrations/state`)}`,
      auth,
      `  --data-urlencode ${shellQuote(`device=${device}`)}`,
    ].join(' \\\n'),
  };
}
