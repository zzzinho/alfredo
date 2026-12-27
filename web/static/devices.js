// 첫 화면. 조작할 수 있는 기기는 줄로, 상태만 있는 기기는 숫자와 말로 보여 준다.
import { h, setIcon, setText, syncList } from './dom.js';
import * as store from './store.js';
import { byKindThenName, canSwitch, degrees, describe, findAction, isOpen, reading, summarize, switchAction } from './model.js';
import { brightnessGauge, openSheet, paint, toggle } from './sheet.js';

function iconName(device, state) {
  if (!device.online) return 'offline';
  if (state.lock === 'unlocked') return 'unlock';
  if (state.contact === 'open') return 'contact_open';
  return device.kind;
}

function controlRow(device) {
  const { id } = device;
  const mark = h('span', { class: 'mark' });
  const name = h('span', { class: 'name' });
  const status = h('span', { class: 'status' });
  const target = h('span', { class: 'row-value', 'aria-hidden': 'true' });
  const power = h('button', { type: 'button', class: 'row-switch', role: 'switch', onclick: () => toggle(id) },
    h('span', { class: 'switch' }));
  const more = h('button', { type: 'button', class: 'row-more', onclick: () => openSheet(id) });
  const dimming = findAction(device, 'set_brightness');
  const gauge = dimming && brightnessGauge(id, dimming);
  const el = h('li', { class: 'row' }, mark, h('div', { class: 'words' }, name, status), target, power, more, gauge?.el);

  return {
    el,
    update(device) {
      const state = store.viewState(device);
      const switchable = canSwitch(device);
      paint(el, device, state);
      el.classList.toggle('offline', !device.online);
      setIcon(mark, iconName(device, state));
      setText(name, device.name);
      setText(status, describe(device, state));
      target.hidden = switchable || !device.online || state.heating_target == null;
      if (!target.hidden) setText(target, degrees(state.heating_target));
      power.hidden = !switchable;
      power.setAttribute('aria-label', `${device.name} 전원`);
      power.setAttribute('aria-checked', String(state.on === true));
      power.disabled = !store.canOperate(device) || !switchAction(device, !state.on);
      if (gauge) {
        gauge.el.hidden = !device.online;
        gauge.input.setAttribute('aria-label', `${device.name} 밝기`);
        gauge.update(state, store.canOperate(device));
      }
      setIcon(more, 'adjust');
      more.setAttribute('aria-label', `${device.name} 조절과 설정`);
    },
  };
}

function readingCell({ id }) {
  const mark = h('span', { class: 'mark' });
  const value = h('span', { class: 'value' });
  const name = h('span', { class: 'name' });
  const button = h('button', { type: 'button', class: 'cell', onclick: () => openSheet(id) }, mark, name, value);
  return {
    el: h('li', {}, button),
    update(device) {
      const state = store.viewState(device);
      button.classList.toggle('open', device.online && isOpen(state));
      button.classList.toggle('offline', !device.online);
      setIcon(mark, iconName(device, state));
      setText(name, device.name);
      setText(value, device.online ? reading(state) : '연결 끊김');
    },
  };
}

export function devicesScreen() {
  const summary = h('h1', { class: 'summary' });
  const controls = h('ul', { class: 'controls' });
  const readings = h('ul', { class: 'readings' });
  const controlSection = h('section', { 'aria-label': '조작할 수 있는 기기' }, controls);
  const readingSection = h('section', { 'aria-labelledby': 'readings-title' },
    h('h2', { id: 'readings-title' }, '문과 센서'), readings);
  const empty = h('div', { class: 'empty' },
    h('div', { class: 'husky', 'aria-hidden': 'true' }),
    h('p', {}, '아직 등록한 기기가 없습니다.'),
    h('a', { class: 'primary', href: '#/add' }, '첫 기기 추가'));
  const body = h('div', { class: 'house' }, controlSection, readingSection);
  const controlCache = new Map();
  const readingCache = new Map();

  return {
    title: '기기',
    el: h('div', { class: 'screen-devices' }, summary, body, empty),
    render() {
      const devices = store.allDevices().sort(byKindThenName);
      const loading = store.getLink() === 'connecting';
      const lines = loading ? ['불러오는 중'] : summarize(devices.map((device) => ({ device, state: store.viewState(device) })));
      // 서버나 컨트롤러에 한 번도 붙지 못했으면 기기가 없는 것이 아니라 모르는 것이다.
      const unknown = !devices.length && (store.getLink() === 'lost' || !store.getController().connected);
      const next = unknown ? ['기기를 불러올 수 없음'] : lines.length ? lines : ['기기'];
      if (summary.innerText !== next.join('\n')) summary.replaceChildren(...next.map((line) => h('span', {}, line)));

      const operableDevices = devices.filter((d) => d.actions?.length);
      const readable = devices.filter((d) => !d.actions?.length);
      syncList(controls, controlCache, operableDevices, (d) => d.id, controlRow);
      syncList(readings, readingCache, readable, (d) => d.id, readingCell);
      controlSection.hidden = !operableDevices.length;
      readingSection.hidden = !readable.length;
      empty.hidden = loading || unknown || devices.length > 0;
      body.hidden = !devices.length;
    },
  };
}
