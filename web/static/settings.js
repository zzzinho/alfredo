// 연결 토큰, 연결 방법, 로그아웃.
import { request } from './api.js';
import { busy, confirmDialog, copyField, h, toast } from './dom.js';
import { icon } from './icons.js';
import * as store from './store.js';
import { METHODS } from './connections.js';

const dateText = (iso) => new Date(iso).toLocaleDateString('ko-KR', { year: 'numeric', month: 'long', day: 'numeric' });
// Go 의 빈 시각(0001년)도 "쓴 적 없음" 이다.
const neverUsed = (iso) => !iso || iso.startsWith('0001-');

function methodItem(method) {
  const guide = method.guide();
  const summary = h('summary', {},
    h('span', {}, h('strong', {}, method.title), h('span', { class: 'hint' }, method.summary)), icon('more'));
  const details = h('details', { id: `method-${method.id}` }, summary, h('div', { class: 'guide' }, guide.body));
  return {
    el: h('li', {}, details),
    update: (state) => guide.update?.(state),
    open() {
      details.open = true;
      summary.focus({ preventScroll: true });
      details.scrollIntoView({ block: 'start' });
    },
  };
}

export function settingsScreen({ onLogout }) {
  const list = h('ul', { class: 'tokens' });
  const listNote = h('p', { class: 'hint', role: 'status' }, '불러오는 중');
  const fresh = h('div', { class: 'fresh' });
  const name = h('input', { id: 'token-name', type: 'text', maxlength: '50', autocomplete: 'off', placeholder: '예: 내 iPhone', required: true });
  const error = h('p', { class: 'error', role: 'alert' });
  const create = h('button', { type: 'submit', class: 'primary' }, '토큰 만들기');
  const methods = METHODS.map(methodItem);
  let created = null; // 방금 만든 토큰. 원문은 이 화면을 떠나면 사라진다.

  function render() {
    const state = { token: created?.token, devices: store.allDevices() };
    for (const method of methods) method.update(state);
  }

  function showCreated(token) {
    created = token;
    render();
    if (!token) {
      fresh.replaceChildren();
      return;
    }
    const title = h('h3', { tabindex: '-1' }, `${token.name} 토큰을 만들었습니다`);
    fresh.replaceChildren(
      h('div', {}, title, h('p', {}, '지금만 볼 수 있습니다. 쓸 곳에 맞는 값을 복사하세요.')),
      ...METHODS.map((method, i) => h('div', { class: 'credential' },
        h('strong', {}, method.credentialLabel),
        method.blocked ? h('p', {}, method.blocked) : copyField(method.credentialLabel, method.credential(token.token)),
        h('button', { type: 'button', class: 'link', onclick: () => methods[i].open() }, method.openLabel))));
    title.focus();
  }

  function tokenItem(token) {
    return h('li', {},
      h('div', {},
        h('strong', {}, token.name),
        h('span', { class: 'hint' }, `${dateText(token.created_at)} 만듦, ${neverUsed(token.last_used_at) ? '쓴 적 없음' : `${dateText(token.last_used_at)} 마지막 사용`}`)),
      h('button', { type: 'button', class: 'danger', 'aria-label': `${token.name} 토큰 폐기`, onclick: () => revoke(token) }, '폐기'));
  }

  async function load() {
    try {
      const { tokens } = await request('GET', '/api/tokens');
      list.replaceChildren(...(tokens ?? []).map(tokenItem));
      listNote.textContent = tokens?.length ? '' : '만든 토큰이 없습니다.';
    } catch (err) {
      listNote.textContent = err.message;
    }
  }

  function revoke(token) {
    confirmDialog({
      title: `${token.name} 토큰 폐기`,
      body: [h('p', {}, '이 토큰을 쓰는 연결은 바로 끊깁니다. 되돌릴 수 없습니다.')],
      action: '폐기',
      run: async () => {
        await request('DELETE', `/api/tokens/${encodeURIComponent(token.id)}`);
        if (created?.id === token.id) showCreated(null);
        await load();
      },
    });
  }

  const form = h('form', {
    onsubmit: (e) => {
      e.preventDefault();
      if (!name.value.trim()) return;
      busy(create, async () => {
        error.textContent = '';
        try {
          showCreated(await request('POST', '/api/tokens', { name: name.value.trim() }));
          name.value = '';
          await load();
        } catch (err) {
          error.textContent = err.message;
        }
      });
    },
  }, h('label', { for: 'token-name' }, '토큰 이름'), h('div', { class: 'field-row' }, name, create), error);

  const logout = h('button', {
    type: 'button', class: 'plain', onclick: () => busy(logout, async () => {
      try {
        await request('POST', '/api/logout');
        onLogout();
      } catch (err) {
        if (err.status !== 401) toast(err.message);
      }
    }),
  }, '로그아웃');

  load();
  return {
    title: '설정',
    el: h('div', { class: 'screen-form' },
      h('h1', {}, '설정'),
      h('section', {}, h('h2', {}, '연결'),
        h('p', {}, '연결 토큰을 만들면 다른 앱이나 스크립트에서 기기를 조작하고 상태를 볼 수 있습니다. 기기 등록과 삭제, 토큰 관리는 할 수 없습니다.'),
        form, fresh,
        h('h3', {}, '만든 토큰'),
        h('p', { class: 'hint' }, '연결마다 하나씩 만드세요. 더 쓰지 않거나 기기를 잃어버렸으면 폐기하세요.'),
        list, listNote),
      h('section', {}, h('h2', {}, '연결 방법'), h('ul', { class: 'methods' }, methods.map((method) => method.el))),
      h('section', {}, h('h2', {}, '이 브라우저'), logout)),
    render,
  };
}
