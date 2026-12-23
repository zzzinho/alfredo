// 서버가 알려 준 상태와, 아직 확인되지 않은 사용자의 조작을 함께 들고 있다.
import { request } from './api.js';

// 명령이 성공한 뒤 이 시간 안에 SSE 가 확인해 주지 않으면 서버 값으로 돌아간다.
const CONFIRM_WINDOW_MS = 3000;

const devices = new Map();
const commissions = new Map();
let controller = { connected: true };
let link = 'connecting'; // connecting | live | lost

// 기기 ID → (조작 종류 → { patch, settled }). 화면은 서버 상태 위에 patch 를 덮어 보여 준다.
const overlays = new Map();
// 기기 ID → 보낼 명령. 종류마다 마지막 것만 남기고 기기마다 한 번에 하나씩 보낸다.
const queues = new Map();

const listeners = new Set();
let scheduled = false;
let onCommandError = () => {};

export function subscribe(fn) { listeners.add(fn); }
export function setCommandErrorHandler(fn) { onCommandError = fn; }

function changed() {
  if (scheduled) return;
  scheduled = true;
  queueMicrotask(() => {
    scheduled = false;
    for (const fn of listeners) fn();
  });
}

export const getDevice = (id) => devices.get(id);
export const allDevices = () => [...devices.values()];
export const allCommissions = () =>
  [...commissions.values()].sort((a, b) => Date.parse(b.started_at) - Date.parse(a.started_at));
export const getController = () => controller;
export const getLink = () => link;
export const canOperate = (device) => device.online && controller.connected;

export function viewState(device) {
  const state = { ...device.state };
  if (device.online) {
    for (const { patch } of overlays.get(device.id)?.values() ?? []) Object.assign(state, patch);
  }
  return state;
}

export function reset() {
  for (const map of [devices, commissions, overlays, queues]) map.clear();
  controller = { connected: true };
  link = 'connecting';
  changed();
}

export function linkLost() {
  link = 'lost';
  changed();
}

const same = (a, b) => (a ?? null) === (b ?? null)
  || (a && b && typeof a === 'object' && a.hue === b.hue && a.saturation === b.saturation);

export function putDevice(device) {
  devices.set(device.id, device);
  const pending = overlays.get(device.id);
  for (const [key, overlay] of pending ?? []) {
    const confirmed = Object.entries(overlay.patch).every(([k, v]) => same(device.state[k], v));
    if (overlay.settled && confirmed) pending.delete(key);
  }
  changed();
}

export function removeDevice(id) {
  devices.delete(id);
  overlays.delete(id);
  queues.delete(id);
  changed();
}

export function putCommission(commission) {
  commissions.set(commission.id, commission);
  changed();
}

const handlers = {
  snapshot(snapshot) {
    controller = snapshot.controller;
    devices.clear();
    commissions.clear();
    link = 'live';
    for (const d of snapshot.devices ?? []) putDevice(d);
    for (const c of snapshot.commissions ?? []) putCommission(c);
    changed();
  },
  device: putDevice,
  device_removed: ({ id }) => removeDevice(id),
  controller(status) { controller = status; changed(); },
  commission: putCommission,
};

export function applyEvent(event, data) { handlers[event]?.(data); }

function overlay(id, key, patch) {
  const entry = { patch, settled: false };
  if (!overlays.has(id)) overlays.set(id, new Map());
  const pending = overlays.get(id);
  pending.delete(key); // 다시 넣어 순서를 맨 뒤로. 나중 조작이 앞 조작을 덮는다.
  pending.set(key, entry);
  changed();
  return entry;
}

function dropOverlay(id, key, entry) {
  const pending = overlays.get(id);
  if (pending?.get(key) !== entry) return; // 더 새로운 조작이 있다
  pending.delete(key);
  changed();
}

// 슬라이더를 끄는 동안. 보내지 않고 화면만 바꾼다. SSE 값이 와도 이 값이 보인다.
export function preview(id, key, patch) { overlay(id, key, patch); }

export function send(id, key, command, patch) {
  const queue = queues.get(id) ?? new Map();
  queues.set(id, queue);
  const entry = overlay(id, key, patch);
  // toggle 은 두 번이면 제자리다. 아직 안 보낸 것과 상쇄한다.
  if (command.action === 'toggle' && queue.get(key)?.command.action === 'toggle') queue.delete(key);
  else queue.set(key, { command, entry });
  pump(id, queue);
}

async function pump(id, queue) {
  if (queue.busy) return;
  queue.busy = true;
  while (queue.size) {
    const [key, { command, entry }] = queue.entries().next().value;
    queue.delete(key);
    try {
      await request('POST', `/api/devices/${encodeURIComponent(id)}/command`, command);
      entry.settled = true;
      setTimeout(dropOverlay, CONFIRM_WINDOW_MS, id, key, entry);
      const device = devices.get(id);
      if (device) putDevice(device); // SSE 가 응답보다 먼저 왔으면 여기서 확인된다
    } catch (err) {
      dropOverlay(id, key, entry);
      if (err.status !== 401) onCommandError(devices.get(id), err);
    }
  }
  queue.busy = false;
}
