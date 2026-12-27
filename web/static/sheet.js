// 기기 하나의 시트. 조절, 이름 바꾸기, 삭제.
import { request } from './api.js';
import { busy, confirmDialog, h, openDialog, setText, toast } from './dom.js';
import { icon } from './icons.js';
import * as store from './store.js';
import { canSwitch, clamp, describe, hueColor, hueName, kelvinColor, kindOf, lampColor, snap, switchAction } from './model.js';

let current = null; // { id, dialog, render }

export function toggle(id) {
  const device = store.getDevice(id);
  const next = !store.viewState(device).on;
  store.send(id, { action: switchAction(device, next) }, { on: next });
}

// 켜진 조명은 제 빛 색으로, 켜진 다른 기기는 한 가지 색으로 칠한다.
export function paint(el, device, state) {
  const on = device.online && state.on === true;
  el.dataset.power = !on ? 'off' : device.kind === 'light' ? 'lamp' : 'on';
  if (device.kind === 'light') el.style.setProperty('--lamp', lampColor(state));
  el.style.setProperty('--level', `${state.brightness ?? 100}%`);
}

// 이어지는 색을 칸으로 나눈 띠로 칠한다. at 은 띠의 왼쪽 끝을 0, 오른쪽 끝을 1 로 본 칸의 가운데다.
const BANDS = 12;
function paintBands(input, colorAt) {
  const stops = Array.from({ length: BANDS }, (_, i) =>
    `${colorAt((i + 0.5) / BANDS)} ${(i / BANDS) * 100}% ${((i + 1) / BANDS) * 100}%`);
  input.style.setProperty('--paint', `linear-gradient(to right, ${stops.join(', ')})`);
}

const SEND_DELAY_MS = 150; // 키보드로 연달아 움직일 때 한 번만 보낸다

// edit(value) 는 그 값으로 바꾸는 { command, patch } 를 준다. grip 은 손가락이 잡는 요소이고, 없으면 손잡이 자신이다.
function slider({ id, field, label, min, max, step, read, text, empty = () => '모름', decorate, edit, grip }) {
  const output = h('output', {});
  const input = h('input', { type: 'range', min, max, step, 'aria-label': label });
  const el = h('div', { class: 'control' }, h('div', { class: 'control-head' }, h('span', {}, label), output), input);
  let rest = 0; // 손대기 전의 손잡이 값
  let pointer = null; // 손잡이를 누르고 있는 포인터
  const settle = () => { if (pointer === null) store.release(id, field, SEND_DELAY_MS); };
  // 제자리에 놓으면 change 가 오지 않으므로 포인터가 떨어지는 것을 직접 본다. 손잡이 밖에서 놓기도 한다.
  const onPointerEnd = (e) => {
    if (e.pointerId !== pointer) return;
    pointer = null;
    document.removeEventListener('pointerup', onPointerEnd, true);
    document.removeEventListener('pointercancel', onPointerEnd, true);
    if (e.type === 'pointercancel') store.dropDraft(id, field);
    else settle();
  };
  (grip ?? input).addEventListener('pointerdown', (e) => {
    if (!e.isPrimary) return;
    pointer = e.pointerId;
    document.addEventListener('pointerup', onPointerEnd, true);
    document.addEventListener('pointercancel', onPointerEnd, true);
  });
  input.addEventListener('input', () => {
    const value = Number(input.value);
    store.draft(id, field, { ...edit(value), moved: value !== rest });
    settle();
  });
  input.addEventListener('change', settle);
  return {
    el,
    input,
    update(state, enabled) {
      const value = read(state);
      input.disabled = !enabled;
      if (value != null && Number(input.value) !== value) input.value = value;
      if (!store.hasDraft(id, field)) rest = Number(input.value);
      const shown = value == null ? empty(state) : text(value);
      setText(output, shown);
      input.setAttribute('aria-valuetext', shown);
      input.style.setProperty('--at', `${((clamp(value ?? min, min, max) - min) / (max - min || 1)) * 100}%`);
      decorate?.(input, state);
    },
  };
}

function rangeSlider(id, spec, { label, field, minStep = 1, text, empty, className, patch, decorate, grip }) {
  const min = spec.min ?? 0;
  const max = spec.max ?? 100;
  const control = slider({
    id, field, label, min, max, step: Math.max(spec.step ?? 1, minStep), text, empty, decorate, grip,
    read: (state) => state[field],
    edit: (value) => ({ command: { action: spec.name, value }, patch: patch(value) }),
  });
  control.el.classList.add(className);
  return [control];
}

function colorSliders(id, spec) {
  const colorNow = () => store.viewState(store.getDevice(id)).color ?? { hue: 30, saturation: 80 };
  const part = (label, key, max, className, text, decorate) => {
    const control = slider({
      id, field: key, label, min: 0, max, step: 1, text, decorate,
      empty: (state) => (state.color_temp ? '색온도 사용 중' : '모름'),
      read: (state) => state.color?.[key],
      edit: (value) => {
        const color = { ...colorNow(), [key]: value };
        return { command: { action: spec.name, color }, patch: { color, color_temp: null } };
      },
    });
    control.el.classList.add(className);
    return control;
  };
  return [
    part('색', 'hue', 360, 'hue', hueName, (input, { color }) => {
      paintBands(input, (at) => hueColor({ hue: at * 360, saturation: 100 }));
      input.style.setProperty('--thumb', hueColor({ hue: color?.hue ?? 0, saturation: 100 }));
    }),
    part('색 진하기', 'saturation', 100, 'saturation', (v) => `${v}%`, (input, { color }) =>
      paintBands(input, (at) => hueColor({ hue: color?.hue ?? 0, saturation: at * 100 }))),
  ];
}

function heatingStepper(id, spec) {
  const min = spec.min ?? 5;
  const max = spec.max ?? 30;
  const step = spec.step ?? 0.5;
  const value = h('output', { class: 'target', 'aria-live': 'polite' });
  const move = (direction) => {
    const now = store.viewState(store.getDevice(id)).heating_target ?? clamp(20, min, max);
    const target = clamp(snap(now + direction * step, step), min, max);
    store.draft(id, 'heating_target', {
      command: { action: spec.name, value: target }, patch: { heating_target: target }, moved: true,
    });
    store.release(id, 'heating_target', 600);
  };
  const down = h('button', { type: 'button', class: 'step', 'aria-label': '목표 온도 내리기', onclick: () => move(-1) }, icon('minus'));
  const up = h('button', { type: 'button', class: 'step', 'aria-label': '목표 온도 올리기', onclick: () => move(1) }, icon('add'));
  return [{
    el: h('div', { class: 'control heating' }, h('div', { class: 'control-head' }, h('span', {}, '난방 목표 온도')),
      h('div', { class: 'stepper' }, down, value, up)),
    update(state, enabled) {
      const target = state.heating_target;
      setText(value, target == null ? '모름' : `${target.toFixed(1)}°`);
      down.disabled = !enabled || (target != null && target <= min);
      up.disabled = !enabled || (target != null && target >= max);
    },
  }];
}

const BRIGHTNESS = {
  label: '밝기', field: 'brightness', className: 'brightness', text: (v) => `${v}%`,
  patch: (brightness) => ({ brightness, on: true }), // 밝기를 정하면 켜진다
};

const DRAG_START_PX = 6; // 이보다 적게 움직이면 끌기가 아니라 누르기다
const GAUGE_THUMB_PX = 12; // style.css 의 눈금 손잡이 폭

// 첫 화면의 밝기 눈금. iOS 는 손잡이를 정확히 잡아야만 끌리므로, 눈금 어디를 잡아도 되게 직접 다룬다.
// 세로로 밀면 브라우저가 스크롤로 보고 pointercancel 을 보내므로 밝기는 그대로다.
export function brightnessGauge(id, spec) {
  const el = h('div', { class: 'gauge' });
  const [{ input, update }] = rangeSlider(id, spec, { ...BRIGHTNESS, grip: el });
  el.append(input);
  let press = null; // { pointer, x, dragging }
  const moveTo = (x) => {
    const box = input.getBoundingClientRect();
    const at = clamp((x - box.left - GAUGE_THUMB_PX / 2) / (box.width - GAUGE_THUMB_PX), 0, 1);
    const [min, max] = [Number(input.min), Number(input.max)];
    input.value = min + at * (max - min);
    input.dispatchEvent(new Event('input'));
  };
  el.addEventListener('pointerdown', (e) => {
    if (input.disabled || !e.isPrimary || e.button !== 0) return;
    press = { pointer: e.pointerId, x: e.clientX, dragging: false };
    el.setPointerCapture(e.pointerId);
  });
  el.addEventListener('pointermove', (e) => {
    if (press?.pointer !== e.pointerId || input.disabled) return;
    press.dragging ||= Math.abs(e.clientX - press.x) >= DRAG_START_PX;
    if (press.dragging) moveTo(e.clientX);
  });
  el.addEventListener('pointerup', (e) => {
    if (press?.pointer !== e.pointerId) return;
    if (!press.dragging && !input.disabled) moveTo(e.clientX);
    press = null;
  });
  el.addEventListener('pointercancel', () => { press = null; });
  return { el, input, update };
}

// 새 조작은 여기에 한 줄 더한다. 표에 없는 조작은 화면에 나오지 않는다.
const CONTROLS = {
  set_brightness: (id, spec) => rangeSlider(id, spec, BRIGHTNESS),
  set_color_temp: (id, spec) => rangeSlider(id, spec, {
    label: '색온도', field: 'color_temp', className: 'color-temp', minStep: 50,
    text: (v) => `${v < 3300 ? '따뜻한 빛' : v < 5000 ? '자연스러운 빛' : '차가운 빛'} ${v}K`,
    empty: (state) => (state.color ? '색 사용 중' : '모름'),
    patch: (color_temp) => ({ color_temp, color: null }),
    decorate: (input) => paintBands(input, (at) => kelvinColor(spec.min + (spec.max - spec.min) * at)),
  }),
  set_color: colorSliders,
  set_heating_target: heatingStepper,
};

function renameForm(id) {
  const input = h('input', { type: 'text', id: 'device-name', maxlength: '60', autocomplete: 'off', enterkeyhint: 'done', 'aria-describedby': 'device-name-error' });
  const save = h('button', { type: 'submit', class: 'secondary' }, '저장');
  const error = h('p', { class: 'error', id: 'device-name-error', role: 'alert' });
  input.value = store.getDevice(id).name;
  const sync = () => { save.disabled = !input.value.trim() || input.value.trim() === store.getDevice(id)?.name; };
  input.addEventListener('input', () => { error.textContent = ''; sync(); });
  sync();
  return h('form', {
    class: 'rename',
    onsubmit: (e) => {
      e.preventDefault();
      if (save.disabled) return;
      busy(save, async () => {
        try {
          store.putDevice(await request('PATCH', `/api/devices/${encodeURIComponent(id)}`, { name: input.value.trim() }));
          input.value = store.getDevice(id).name;
          input.blur();
          toast('이름을 바꿨습니다', 'info');
        } catch (err) {
          error.textContent = err.message;
        }
        sync();
      });
    },
  }, h('label', { for: 'device-name' }, '이름'), h('div', { class: 'field-row' }, input, save), error);
}

function confirmDelete(device) {
  const siblings = store.allDevices().filter((d) => d.node_id === device.node_id && d.id !== device.id);
  confirmDialog({
    title: `${device.name} 삭제`,
    body: [
      siblings.length > 0 && h('p', {}, '한 제품에 들어 있는 기기라 아래 기기도 함께 사라집니다.'),
      siblings.length > 0 && h('ul', { class: 'siblings' }, siblings.map((d) => h('li', {}, d.name))),
      h('p', {}, device.online
        ? '다시 쓰려면 기기를 새로 등록해야 합니다.'
        : '지금 연결이 끊겨 있어 기기에는 등록 정보가 남습니다. 다시 등록하려면 먼저 기기를 공장 초기화해야 합니다.'),
    ].filter(Boolean),
    action: siblings.length ? `기기 ${siblings.length + 1}개 삭제` : '삭제',
    run: async () => {
      await request('DELETE', `/api/nodes/${encodeURIComponent(device.node_id)}`);
      current?.dialog.close();
      for (const d of [device, ...siblings]) store.removeDevice(d.id);
      toast(`${device.name} 삭제했습니다`, 'info');
    },
  });
}

export function openSheet(id) {
  const device = store.getDevice(id);
  if (!device) return;
  const title = h('h2', { tabindex: '-1' });
  const status = h('p', { class: 'sheet-status' });
  const close = h('button', { type: 'button', class: 'icon-button', 'aria-label': '닫기' }, icon('close'));
  const power = h('button', { type: 'button', class: 'power', role: 'switch', onclick: () => toggle(id) });
  const controls = (device.actions ?? []).flatMap((spec) => CONTROLS[spec.name]?.(id, spec) ?? []);
  const head = h('header', { class: 'sheet-head' }, h('div', {}, title, status), close);
  const product = [device.vendor, device.product].filter(Boolean).join(' ');

  const dialog = openDialog('sheet', device.name,
    head,
    h('div', { class: 'sheet-body' },
      canSwitch(device) && power,
      controls.map((c) => c.el),
      renameForm(id),
      h('p', { class: 'facts' }, [kindOf(device).label, product, `기기 ID ${device.id}`].filter(Boolean).join(' · ')),
      h('button', { type: 'button', class: 'danger', onclick: () => confirmDelete(store.getDevice(id)) }, '기기 삭제')));
  // 제목부터 읽히게 한다. 이름 칸에 포커스가 가면 키보드가 올라온다.
  title.focus({ preventScroll: true });
  close.addEventListener('click', () => dialog.close());
  dialog.addEventListener('close', () => {
    store.finishDrafts(id);
    if (current?.dialog === dialog) current = null;
  });

  current = {
    dialog,
    render() {
      const now = store.getDevice(id);
      if (!now) {
        dialog.close();
        return;
      }
      const state = store.viewState(now);
      const enabled = store.canOperate(now);
      setText(title, now.name);
      setText(status, describe(now, state));
      dialog.setAttribute('aria-label', now.name);
      paint(dialog, now, state);
      setText(power, state.on ? '끄기' : '켜기');
      power.setAttribute('aria-label', `${now.name} 전원`);
      power.setAttribute('aria-checked', String(state.on === true));
      power.disabled = !enabled || !switchAction(now, !state.on);
      for (const control of controls) control.update(state, enabled);
    },
  };
  current.render();
}

export const renderSheet = () => current?.render();
