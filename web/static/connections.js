// 토큰으로 연결하는 방법. 새 방법은 METHODS 에 항목 하나를 더한다.
import { copyBlock, copyField, h } from './dom.js';
import { curlExamples } from './model.js';

const DOCS = 'https://github.com/zzzinho/alfredo/blob/main/docs/';

const origin = location.origin;
const localOnly = ['localhost', '127.0.0.1', '[::1]'].includes(location.hostname);
const standalone = matchMedia('(display-mode: standalone)').matches || navigator.standalone === true;

const docLink = (file, text) => h('a', { class: 'link', href: DOCS + file, target: '_blank', rel: 'noopener' }, text);

function shortcutGuide() {
  const more = docLink('shortcuts.md', 'Siri와 자동화에 쓰는 방법 (GitHub)');
  // 홈 화면 앱에서 파일을 열면 iOS 미리보기가 화면을 덮고 돌아올 길이 없다.
  if (standalone) {
    return { body: [
      h('p', {}, '설치는 Safari에서 합니다. 아래 주소를 Safari에서 열고 로그인한 뒤, 이 항목을 펴면 설치 순서가 나옵니다.'),
      copyField('Safari에서 열 주소', `${origin}/#/settings`), more] };
  }
  return { body: [
    h('ol', { class: 'steps' },
      h('li', {}, h('h3', {}, '연결 정보 복사'),
        h('p', {}, localOnly
          ? '지금 주소는 이 컴퓨터에서만 열립니다. iPhone의 Safari에서 이 화면을 열어 토큰을 만드세요.'
          : '위에서 토큰을 만들고, 토큰과 함께 나온 연결 정보를 복사합니다.')),
      h('li', {}, h('h3', {}, '단축어 내려받기'),
        h('a', { class: 'secondary', href: '/alfredo.shortcut', download: '기기 조작.shortcut' }, '단축어 내려받기'),
        h('p', { class: 'hint' }, 'Safari 주소 막대의 페이지 메뉴에서 "다운로드"를 열고 파일을 누르면 단축어 앱이 열립니다.')),
      h('li', {}, h('h3', {}, '단축어 앱에서 마무리'),
        h('p', {}, '"단축어 설정"을 누르고 연결 정보를 붙여 넣은 뒤 "단축어 추가"를 누릅니다. 처음 실행할 때 연결을 묻는 창이 뜨면 허용합니다.'),
        h('p', { class: 'hint' }, '다시 설치할 때는 단축어 앱의 "기기 조작"과 파일 앱에 내려받은 파일을 먼저 지우세요. 남아 있으면 같은 단축어가 두 개 생깁니다.'))),
    more] };
}

function httpGuide() {
  const command = copyBlock('조작하기');
  const state = copyBlock('상태 보기');
  const hint = h('p', { class: 'hint' });
  return {
    body: [
      h('div', { class: 'code' }, h('h3', {}, '서버 주소'), copyField('서버 주소', origin),
        localOnly && h('p', { class: 'hint' }, '이 주소는 이 컴퓨터에서만 열립니다.')),
      hint, command.el, state.el,
      docLink('API.md', 'API 문서 (GitHub)')],
    update({ token, devices }) {
      const examples = curlExamples({ origin, token, devices });
      command.set(examples.command);
      state.set(examples.state);
      hint.textContent = token
        ? '방금 만든 토큰을 넣은 예시입니다. macOS나 Linux의 터미널에 그대로 붙여 넣으세요.'
        : 'macOS나 Linux의 터미널에서 실행하는 예시입니다. "내토큰"을 만든 토큰으로 바꾸세요.';
    },
  };
}

// credential(token) 은 이 방법에 붙여 넣을 값이다. 줄 수 없으면 blocked 에 이유를 적는다.
// guide() 는 펼쳤을 때의 내용이다. update 가 있으면 토큰이나 기기가 바뀔 때마다 불린다.
export const METHODS = [
  {
    id: 'shortcuts',
    title: 'iPhone 단축어',
    summary: 'Siri, 제어 센터, 홈 화면에서 기기를 조작합니다.',
    credentialLabel: 'iPhone 단축어에 넣을 연결 정보',
    credential: (token) => `${origin} ${token}`,
    blocked: localOnly && '지금 주소는 이 컴퓨터에서만 열립니다. 연결 정보는 iPhone의 Safari에서 이 화면을 열어 만드세요.',
    openLabel: '단축어 설치 순서 보기',
    guide: shortcutGuide,
  },
  {
    id: 'http',
    title: 'HTTP API',
    summary: '스크립트나 HTTP 요청을 보내는 도구에서 기기를 조작합니다.',
    credentialLabel: 'HTTP API에 쓸 토큰',
    credential: (token) => token,
    openLabel: '주소와 curl 예시 보기',
    guide: httpGuide,
  },
];
