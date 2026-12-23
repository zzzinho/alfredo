// DOM 도우미. 문자열은 언제나 텍스트 노드로 들어간다.
import { icon } from './icons.js';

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
