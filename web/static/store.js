// 서버가 알려 준 상태와, 아직 확인되지 않은 사용자의 조작을 함께 들고 있다.
import { request } from './api.js';

// 명령이 성공한 뒤 이 시간 안에 SSE 가 확인해 주지 않으면 서버 값으로 돌아간다.
const CONFIRM_WINDOW_MS = 3000;

const devices = new Map();
const commissions = new Map();
let controller = { connected: true };
let link = 'connecting'; // connecting | live | lost
let stale = false;

// 화면은 서버 상태 위에 ops 와 drafts 의 patch 를 차례로 덮어 보여 준다.
// 보냈거나 보낼 조작. 한 순서대로 기기마다 하나씩 보낸다.
let ops = []; // { id, command, patch, phase: queued | sending | settling }
// 아직 보내기로 정하지 않은 조작. timer 가 없으면 손에 쥐고 있고, 있으면 놓아서 곧 보낸다.
let drafts = []; // { id, field, command, patch, moved, timer }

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
export const canOperate = (device) => device.online && controller.connected && !(stale && link === 'lost');

export function viewState(device) {
  const state = { ...device.state };
  if (device.online) {
    for (const { id, patch } of [...ops, ...drafts]) if (id === device.id) Object.assign(state, patch);
  }
  return state;
}

export function reset() {
  devices.clear();
  commissions.clear();
  ops = [];
  drafts = [];
  stale = false;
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
  dropConfirmed(device);
  dropUnreachableDrafts();
  changed();
}

export function removeDevice(id) {
  devices.delete(id);
  ops = ops.filter((op) => op.id !== id);
  drafts = drafts.filter((d) => d.id !== id);
  changed();
}

export function putCommission(commission) {
  commissions.set(commission.id, commission);
  changed();
}

const handlers = {
  snapshot(snapshot) {
    controller = snapshot.controller;
    const ids = new Set(snapshot.devices?.map((d) => d.id));
    for (const id of [...devices.keys()]) if (!ids.has(id)) removeDevice(id);
    commissions.clear();
    link = 'live';
    stale = false;
    for (const d of snapshot.devices ?? []) putDevice(d);
    for (const c of snapshot.commissions ?? []) putCommission(c);
    changed();
  },
  device: putDevice,
  device_removed: ({ id }) => removeDevice(id),
  controller(status) { controller = status; dropUnreachableDrafts(); changed(); },
  commission: putCommission,
};

export function applyEvent(event, data) { handlers[event]?.(data); }

const isHeld = (draft) => !draft.timer;
const covers = (patch, older) => Object.keys(older).every((field) => field in patch);

// 화면이 숨겨졌다. 돌아와서 전체 상태를 새로 받을 때까지는 지금 가진 값을 믿지 않는다.
export function suspend() {
  finishDrafts();
  stale = true;
}

const accepts = (id) => !stale && devices.has(id) && canOperate(devices.get(id));

export const hasDraft = (id, field) => drafts.some((d) => d.id === id && d.field === field);

// 손잡이가 움직였다. moved 가 거짓이면 처음 자리로 돌아온 것이라 놓아도 보낼 것이 없다.
export function draft(id, field, { command, patch, moved }) {
  if (accepts(id)) {
    commitReleased(id, field);
    drafts = drafts.filter((d) => {
      if (d.id !== id || d.field !== field) return true;
      clearTimeout(d.timer);
      return false;
    });
    drafts.push({ id, field, command, patch, moved, timer: 0 });
  }
  changed(); // 받지 않았어도 손잡이는 제자리로 돌아가야 한다
}

export function release(id, field, delay) {
  const draft = drafts.find((d) => d.id === id && d.field === field);
  if (!draft) return;
  if (!draft.moved) {
    dropDraft(id, field);
    return;
  }
  clearTimeout(draft.timer);
  draft.timer = setTimeout(commit, delay, draft);
}

export function dropDraft(id, field) {
  drafts = drafts.filter((d) => d.id !== id || d.field !== field);
  changed();
}

// 더 기다릴 수 없다. 이미 놓은 것은 지금 보내고, 아직 쥐고 있는 것은 버린다.
export function finishDrafts(id) {
  for (const draft of drafts.filter((d) => id === undefined || d.id === id)) {
    if (isHeld(draft)) dropDraft(draft.id, draft.field);
    else commit(draft);
  }
}

function commit(draft) {
  if (!drafts.includes(draft)) return;
  clearTimeout(draft.timer);
  drafts = drafts.filter((d) => d !== draft);
  enqueue(draft.id, draft.command, draft.patch);
}

// 놓고 나서 기다리던 조작이 뒤에 한 조작보다 늦게 나가지 않게 한다.
function commitReleased(id, exceptField) {
  for (const draft of drafts.filter((d) => d.id === id && d.field !== exceptField && !isHeld(d))) commit(draft);
}

function dropUnreachableDrafts() {
  drafts = drafts.filter((d) => !isHeld(d) || canOperate(devices.get(d.id)));
}

export function send(id, command, patch) {
  if (!accepts(id)) return;
  commitReleased(id);
  enqueue(id, command, patch);
}

function enqueue(id, command, patch) {
  const queued = ops.filter((op) => op.id === id && op.phase === 'queued');
  if (command.action === 'toggle') {
    // 두 번이면 제자리다. 다만 그 사이에 켜짐을 정하는 조작이 있으면 상쇄되지 않는다.
    const last = queued.findLast((op) => 'on' in op.patch);
    if (last?.command.action === 'toggle') {
      dropOp(last);
      return;
    }
  } else {
    for (const op of queued) if (covers(patch, op.patch)) dropOp(op);
  }
  ops.push({ id, command, patch, phase: 'queued' });
  changed();
  pump(id);
}

function dropOp(op) {
  if (!ops.includes(op)) return false;
  ops = ops.filter((o) => o !== op);
  changed();
  return true;
}

function dropConfirmed(device) {
  for (const op of ops.filter((o) => o.id === device.id && o.phase === 'settling')) {
    if (Object.entries(op.patch).every(([field, v]) => same(device.state[field], v))) dropOp(op);
  }
}

async function pump(id) {
  const mine = ops.filter((op) => op.id === id);
  const op = mine.find((o) => o.phase === 'queued');
  if (!op || mine.some((o) => o.phase === 'sending')) return;
  op.phase = 'sending';
  try {
    await request('POST', `/api/devices/${encodeURIComponent(id)}/command`, op.command);
    // 앞 조작이 정한 값 중 이번에 덮인 것은 이제 확인될 수 없다.
    for (const older of ops.filter((o) => o.id === id && o.phase === 'settling')) {
      for (const field of Object.keys(op.patch)) delete older.patch[field];
    }
    op.phase = 'settling';
    setTimeout(dropOp, CONFIRM_WINDOW_MS, op);
    const device = devices.get(id);
    if (device) dropConfirmed(device); // SSE 가 응답보다 먼저 왔으면 여기서 확인된다
  } catch (err) {
    if (dropOp(op) && err.status !== 401) onCommandError(devices.get(id), err);
  }
  pump(id);
}
