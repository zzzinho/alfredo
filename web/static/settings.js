// 단축어 토큰과 설치 안내, 로그아웃.
import { request } from './api.js';
import { busy, confirmDialog, copyField, h, toast } from './dom.js';

const dateText = (iso) => new Date(iso).toLocaleDateString('ko-KR', { year: 'numeric', month: 'long', day: 'numeric' });
// Go 의 빈 시각(0001년)도 "쓴 적 없음" 이다.
const neverUsed = (iso) => !iso || iso.startsWith('0001-');

const localOnly = ['localhost', '127.0.0.1', '[::1]'].includes(location.hostname);
const standalone = matchMedia('(display-mode: standalone)').matches || navigator.standalone === true;

export function settingsScreen({ onLogout }) {
  const list = h('ul', { class: 'tokens' });
  const listNote = h('p', { class: 'hint', role: 'status' }, '불러오는 중');
  const fresh = h('div', { class: 'fresh', 'aria-live': 'polite' });
  const name = h('input', { id: 'token-name', type: 'text', maxlength: '50', autocomplete: 'off', placeholder: '내 iPhone', required: true });
  const error = h('p', { class: 'error', role: 'alert' });
  const create = h('button', { type: 'submit', class: 'primary' }, '토큰 만들기');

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
      body: [h('p', {}, '이 토큰을 넣은 단축어는 바로 동작하지 않습니다. 되돌릴 수 없습니다.')],
      action: '폐기',
      run: async () => {
        await request('DELETE', `/api/tokens/${encodeURIComponent(token.id)}`);
        if (fresh.dataset.id === String(token.id)) fresh.replaceChildren();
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
          const token = await request('POST', '/api/tokens', { name: name.value.trim() });
          fresh.dataset.id = token.id;
          fresh.replaceChildren(
            h('p', {}, h('strong', {}, `${token.name} 토큰`), ' 지금만 볼 수 있습니다. 화면을 떠나기 전에 복사하세요.'),
            copyField('토큰', token.token));
          name.value = '';
          name.blur();
          await load();
        } catch (err) {
          error.textContent = err.message;
        }
      });
    },
  }, h('label', { for: 'token-name' }, '토큰을 넣을 기기 이름'), h('div', { class: 'field-row' }, name, create), error);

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
      h('section', {},
        h('h2', {}, 'iPhone 단축어 설치'),
        h('p', {}, '단축어를 설치하면 Siri, 제어 센터, 홈 화면에서 기기를 켜고 끌 수 있습니다. 설치 중에 서버 주소와 토큰을 묻습니다.'),
        h('ol', { class: 'steps' },
          h('li', {}, h('h3', {}, '토큰 만들고 복사'), form, fresh),
          h('li', {}, h('h3', {}, '서버 주소 복사'), copyField('서버 주소', location.origin),
            localOnly && h('p', { class: 'hint' }, '이 주소는 이 컴퓨터에서만 열립니다. iPhone에서 이 화면을 열어 그 주소를 복사하세요.')),
          h('li', {}, h('h3', {}, '단축어 내려받기'),
            h('a', { class: 'secondary', href: '/alfredo.shortcut', download: '기기 조작.shortcut' }, '단축어 내려받기'),
            h('p', { class: 'hint' }, standalone
              ? '홈 화면에서 연 이 화면에서 내려받지 못하면 Safari에서 같은 주소를 열어 주세요.'
              : 'Safari 주소 막대의 페이지 메뉴에서 "다운로드"를 열고 파일을 누르면 단축어 앱이 열립니다.')),
          h('li', {}, h('h3', {}, '단축어 앱에서 마무리'),
            h('p', {}, '"단축어 설정"을 누르고 서버 주소와 토큰을 차례로 붙여 넣은 뒤 "단축어 추가"를 누릅니다. 처음 실행할 때 연결을 묻는 창이 뜨면 허용합니다.'),
            h('p', { class: 'hint' }, '다시 설치할 때는 단축어 앱의 "기기 조작"과 파일 앱에 내려받은 파일을 먼저 지우세요. 남아 있으면 같은 단축어가 두 개 생깁니다.')))),
      h('section', {}, h('h2', {}, '만든 토큰'),
        h('p', { class: 'hint' }, '토큰으로는 기기 조작과 상태 확인만 할 수 있습니다. iPhone을 바꾸거나 잃어버렸으면 폐기하세요.'),
        list, listNote),
      h('section', {}, h('h2', {}, '이 브라우저'), logout)),
    render() {},
  };
}
