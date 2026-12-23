// 페어링 코드로 기기를 등록하고 진행을 보여 준다.
import { request } from './api.js';
import { busy, h, setText, syncList } from './dom.js';
import * as store from './store.js';
import { parsePairingCode } from './model.js';
import { openSheet } from './sheet.js';

const TITLES = { running: '등록하는 중', succeeded: '완료', failed: '실패' };

function elapsed(startedAt) {
  const s = Math.max(0, Math.floor((Date.now() - Date.parse(startedAt)) / 1000));
  return s < 60 ? `${s}초 지남` : `${Math.floor(s / 60)}분 ${s % 60}초 지남`;
}

function jobEntry() {
  const title = h('strong', {});
  const time = h('span', { class: 'job-time', 'aria-hidden': 'true' });
  const message = h('p', {});
  const devices = h('ul', { class: 'job-devices' });
  const el = h('li', { class: 'job' },
    h('div', { class: 'job-head' }, title, time), h('div', { class: 'progress', 'aria-hidden': 'true' }), message, devices);
  const cache = new Map();
  return {
    el,
    update(job) {
      el.dataset.status = job.status;
      setText(title, TITLES[job.status] ?? job.status);
      setText(time, job.status === 'running' ? elapsed(job.started_at) : '');
      setText(message, job.message);
      const added = (job.device_ids ?? []).map(store.getDevice).filter(Boolean);
      syncList(devices, cache, added, (d) => d.id, (d) => {
        const button = h('button', { type: 'button', class: 'secondary', onclick: () => openSheet(d.id) });
        return { el: h('li', {}, button), update: (now) => setText(button, `${now.name} 이름 바꾸기`) };
      });
    },
  };
}

export function addScreen() {
  const input = h('input', {
    id: 'code', type: 'text', autocomplete: 'off', autocapitalize: 'characters', autocorrect: 'off', spellcheck: 'false',
    enterkeyhint: 'go', placeholder: '1234-567-8901', 'aria-describedby': 'code-hint code-error',
  });
  const error = h('p', { class: 'error', id: 'code-error', role: 'alert' });
  const submit = h('button', { type: 'submit', class: 'primary' }, '등록 시작');
  const jobs = h('ul', { class: 'jobs', 'aria-live': 'polite' });
  const cache = new Map();
  let checking = false; // 서버가 등록을 시작해도 되는지 확인하는 중
  let submitted = null; // 성공하면 입력 칸을 비운다. 실패하면 고쳐 쓸 수 있게 남긴다.

  input.addEventListener('input', () => { error.textContent = ''; });
  const form = h('form', {
    onsubmit: (e) => {
      e.preventDefault();
      const code = parsePairingCode(input.value);
      if (!code) {
        error.textContent = '숫자 11자리나 21자리, 또는 MT:로 시작하는 코드를 넣어 주세요.';
        input.focus();
        return;
      }
      busy(submit, async () => {
        error.textContent = '';
        checking = true;
        render();
        try {
          const job = await request('POST', '/api/commissions', { code });
          submitted = job.id;
          // SSE 가 더 새로운 상태를 먼저 알렸을 수 있다.
          if (!store.allCommissions().some((c) => c.id === job.id)) store.putCommission(job);
          input.blur();
        } catch (err) {
          error.textContent = err.message;
        } finally {
          checking = false;
          render();
        }
      });
    },
  },
  h('label', { for: 'code' }, '페어링 코드'),
  input,
  h('p', { class: 'hint', id: 'code-hint' }, '기기나 설명서의 QR 코드 옆에 있는 숫자입니다. QR 코드를 읽은 MT: 문자열도 됩니다.'),
  error, submit);

  const timer = setInterval(render, 1000);
  function render() {
    const list = store.allCommissions().slice(0, 5);
    syncList(jobs, cache, list, (job) => job.id, jobEntry);
    jobs.hidden = !list.length;
    const running = list.some((job) => job.status === 'running');
    submit.disabled = running;
    const checkingText = store.getController().connected ? '기기 확인하는 중' : '컨트롤러에 연결하는 중';
    setText(submit, running ? '등록하는 중' : checking ? checkingText : '등록 시작');
    if (list.some((job) => job.id === submitted && job.status === 'succeeded')) {
      input.value = '';
      submitted = null;
    }
  }

  return {
    title: '기기 추가',
    el: h('div', { class: 'screen-form' },
      h('h1', {}, '기기 추가'), form, jobs,
      h('section', {},
        h('h2', {}, 'iPhone 홈 앱에 이미 있는 기기'),
        h('p', {}, '홈 앱에서 기기 설정을 열고 "페어링 모드 켜기"를 누르면 새 코드가 나옵니다. 그 코드를 여기에 넣으면 두 곳에서 함께 쓸 수 있습니다.'))),
    render,
    destroy: () => clearInterval(timer),
  };
}
