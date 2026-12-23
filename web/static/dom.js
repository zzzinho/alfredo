// DOM 도우미. 문자열은 언제나 텍스트 노드로 들어간다.

export function h(tag, props = {}, ...children) {
  const el = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (value == null || value === false) continue;
    if (key.startsWith('on')) el.addEventListener(key.slice(2), value);
    else if (value === true) el.setAttribute(key, '');
    else el.setAttribute(key, value);
  }
  el.append(...children.flat().filter((c) => c != null && c !== false));
  return el;
}

// 24×24 선 그림. body 는 켜지거나 열렸을 때 채워지는 부분이다.
const ICONS = {
  light: { line: 'M12 2v5M9.5 20.5h5M5 15c.4-4.600 3.200-8 7-8s6.600 3.400 7 8z', body: 'M5 15c.4-4.600 3.200-8 7-8s6.600 3.400 7 8z', on: 'M8 18l-1 2.500M16 18l1 2.500M12 18v3' },
  plug: { line: 'M8.500 3v5M15.500 3v5M6 8h12v4a6 6 0 0 1-12 0zM12 18v3.500', body: 'M6 8h12v4a6 6 0 0 1-12 0z' },
  other: { line: 'M5 5h14v14H5zM9 12h6', body: '' },
  thermostat: { line: 'M12 21a8.500 8.500 0 1 1 0-17 8.500 8.500 0 0 1 0 17zM12 12.500l3.500-4M12 6.500v.5M6 12.500h.5M17.500 12.500h.5', body: '' },
  lock: { line: 'M5.500 11h13v9.500h-13zM8.500 11V7.500a3.500 3.500 0 0 1 7 0V11M12 14.500v2.500', body: '' },
  unlock: { line: 'M5.500 11h13v9.500h-13zM8.500 11V6.500a3.500 3.500 0 0 1 6.800-1.200M12 14.500v2.500', body: '' },
  contact_sensor: { line: 'M6 3h12v18H6zM14.500 12h.5M3 21h18', body: '' },
  contact_open: { line: 'M6 3h12v18M6 3l8 3v17.500L6 21zM11 13h.5M3 21h3M18 21h3', body: '' },
  temperature_sensor: { line: 'M9.500 13.500V5.500a2.500 2.500 0 0 1 5 0v8a4.500 4.500 0 1 1-5 0zM12 9v8', body: '' },
  humidity_sensor: { line: 'M12 3c3.500 4.300 6 7.500 6 11a6 6 0 0 1-12 0c0-3.500 2.500-6.700 6-11zM9 14.500a3 3 0 0 0 3 3', body: '' },
  offline: { line: 'M4 4l16 16M7 10.500a8 8 0 0 1 2.500-1.500M4 7.500A13 13 0 0 1 6 6M12 5a13 13 0 0 1 8 2.500M14.500 9.200A8 8 0 0 1 17 10.500M9.800 13.800a4 4 0 0 1 3.200-.6M12 18h.01', body: '' },
  adjust: { line: 'M4 8h9M17 8h3M4 16h3M11 16h9M15 5.500v5M9 13.500v5', body: '' },
  more: { line: 'M9 5l7 7-7 7', body: '' },
  close: { line: 'M6 6l12 12M18 6L6 18', body: '' },
  home: { line: 'M4 11l8-7 8 7v9.500H4zM10 20.500V14h4v6.500', body: '' },
  add: { line: 'M12 5v14M5 12h14', body: '' },
  settings: { line: 'M4 7h16M4 12h16M4 17h16M8 5v4M16 10v4M10 15v4', body: '' },
  minus: { line: 'M5 12h14', body: '' },
};

const SVG = 'http://www.w3.org/2000/svg';
export function icon(name) {
  const shape = ICONS[name] ?? ICONS.other;
  const svg = document.createElementNS(SVG, 'svg');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('class', 'icon');
  svg.setAttribute('aria-hidden', 'true');
  for (const part of ['body', 'line', 'on']) {
    if (!shape[part]) continue;
    const path = document.createElementNS(SVG, 'path');
    path.setAttribute('d', shape[part]);
    path.setAttribute('class', `icon-${part}`);
    svg.append(path);
  }
  return svg;
}

export function setIcon(holder, name) {
  if (holder.dataset.icon === name) return;
  holder.dataset.icon = name;
  holder.replaceChildren(icon(name));
}

export function setText(el, text) {
  if (el.textContent !== text) el.textContent = text;
}

// 요소를 다시 만들지 않고 목록을 맞춘다. 포커스와 전환 효과가 유지된다.
export function syncList(container, cache, items, keyOf, create) {
  const keys = new Set(items.map(keyOf));
  for (const [key, entry] of cache) {
    if (keys.has(key)) continue;
    entry.el.remove();
    cache.delete(key);
  }
  items.forEach((item, i) => {
    const key = keyOf(item);
    if (!cache.has(key)) cache.set(key, create(item));
    const entry = cache.get(key);
    if (container.children[i] !== entry.el) container.insertBefore(entry.el, container.children[i] ?? null);
    entry.update(item);
  });
}

const toastEl = h('div', { class: 'toast', role: 'alert' });
let toastTimer = 0;
export function toast(message, tone = 'error') {
  // 모달이 열려 있으면 바깥은 가려지고 읽히지 않으므로 맨 위 모달 안에 띄운다.
  const host = [...document.querySelectorAll('dialog[open]')].pop() ?? document.body;
  if (toastEl.parentNode !== host) host.append(toastEl);
  toastEl.dataset.tone = tone;
  toastEl.textContent = '';
  setTimeout(() => { toastEl.textContent = message; }, 30);
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => toastEl.remove(), 6000);
}

export function openDialog(className, label, ...children) {
  const dialog = h('dialog', { class: className, 'aria-label': label }, ...children);
  dialog.addEventListener('click', (e) => { if (e.target === dialog) dialog.close(); });
  dialog.addEventListener('close', () => {
    if (dialog.contains(toastEl)) document.body.append(toastEl);
    dialog.remove();
  });
  document.body.append(dialog);
  dialog.showModal();
  return dialog;
}

// 되돌릴 수 없는 일 앞의 확인. run 이 실패하면 닫지 않고 이유를 보여 준다.
export function confirmDialog({ title, body, action, run }) {
  const error = h('p', { class: 'error', role: 'alert' });
  const go = h('button', { type: 'button', class: 'danger-solid' }, action);
  const cancel = h('button', { type: 'button', class: 'plain', autofocus: true }, '취소');
  const dialog = openDialog('confirm', title, h('h2', {}, title), ...body, error,
    h('div', { class: 'actions' }, cancel, go));
  cancel.addEventListener('click', () => dialog.close());
  go.addEventListener('click', () => busy(go, async () => {
    error.textContent = '';
    try {
      await run();
      dialog.close();
    } catch (err) {
      error.textContent = err.message;
    }
  }));
}

export async function busy(button, work) {
  if (button.getAttribute('aria-busy') === 'true') return;
  button.setAttribute('aria-busy', 'true');
  try {
    await work();
  } finally {
    button.removeAttribute('aria-busy');
  }
}

// navigator.clipboard 는 HTTPS 에서만 있다. 집 안의 평문 HTTP 에서는 선택 후 복사 명령을 쓴다.
async function copyText(text, near) {
  if (navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text);
      return true;
    } catch { /* 권한이 없으면 아래 방법으로 */ }
  }
  const area = h('textarea', { class: 'copy-source', readonly: true, 'aria-hidden': 'true', tabindex: '-1' });
  area.value = text;
  near.after(area);
  area.focus({ preventScroll: true });
  area.setSelectionRange(0, text.length);
  const ok = document.execCommand('copy');
  area.remove();
  near.focus({ preventScroll: true });
  return ok;
}

function copyButton(label, read, select) {
  const text = h('span', {}, '복사');
  const button = h('button', { type: 'button', class: 'secondary' }, h('span', { class: 'visually-hidden' }, `${label} `), text);
  const status = h('span', { class: 'visually-hidden', role: 'status' });
  let timer = 0;
  button.addEventListener('click', async () => {
    const ok = await copyText(read(), button);
    if (!ok) {
      select();
      toast('복사하지 못했습니다. 선택된 글자를 길게 눌러 복사하세요');
      return;
    }
    text.textContent = '복사됨';
    status.textContent = `${label} 복사됨`;
    clearTimeout(timer);
    timer = setTimeout(() => { text.textContent = '복사'; status.textContent = ''; }, 2000);
  });
  return [button, status];
}

// 읽기 전용 값과 복사 버튼.
export function copyField(label, value) {
  const field = h('input', { type: 'text', readonly: true, value, 'aria-label': label, spellcheck: 'false' });
  return h('div', { class: 'copy' }, field, copyButton(label, () => value, () => { field.focus(); field.select(); }));
}

// 여러 줄 명령과 복사 버튼. 내용은 set 으로 바꾼다.
export function copyBlock(label) {
  const code = h('pre', {});
  return {
    el: h('div', { class: 'code' },
      h('div', { class: 'code-head' }, h('strong', {}, label),
        copyButton(label, () => code.textContent, () => getSelection().selectAllChildren(code))), code),
    set: (text) => setText(code, text),
  };
}
