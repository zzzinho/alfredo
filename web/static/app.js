import { openEvents, request, setUnauthorizedHandler } from './api.js';
import { busy, setText, toast } from './dom.js';
import { icon } from './icons.js';
import * as store from './store.js';
import { devicesScreen } from './devices.js';
import { renderSheet } from './sheet.js';
import { addScreen } from './add.js';
import { settingsScreen } from './settings.js';

const $ = (id) => document.getElementById(id);
const loginView = $('login');
const shell = $('shell');
const notice = $('notice');
const password = $('password');
const loginError = $('login-error');

const SCREENS = {
  '#/devices': devicesScreen,
  '#/add': addScreen,
  '#/settings': () => settingsScreen({ onLogout: showLogin }),
};

let events = null;
let screen = null;
let revealTimer = 0;
let resumeTimer = 0;

// 돌아와서 이 시간 안에 새 상태를 받으면 끊겼다고 알리지 않는다.
const RESUME_GRACE_MS = 2000;

function closeDialogs() {
  for (const dialog of document.querySelectorAll('dialog[open]')) dialog.close();
}

function showScreen() {
  const hash = SCREENS[location.hash] ? location.hash : '#/devices';
  closeDialogs();
  screen?.destroy?.();
  screen = SCREENS[hash]();
  $('screen').replaceChildren(screen.el);
  screen.render();
  document.title = `${screen.title} · Alfredo`;
  for (const link of document.querySelectorAll('.tabs a')) {
    if (link.hash === hash) link.setAttribute('aria-current', 'page');
    else link.removeAttribute('aria-current');
  }
  scrollTo(0, 0);
}

function showLogin() {
  if (!loginView.hidden) return;
  clearTimeout(revealTimer);
  endResume();
  events?.close();
  events = null;
  closeDialogs();
  screen?.destroy?.();
  screen = null;
  $('screen').replaceChildren();
  store.reset();
  shell.hidden = true;
  loginView.hidden = false;
  document.title = 'Alfredo';
  password.value = '';
  loginError.textContent = '';
  password.focus();
}

function start() {
  loginView.hidden = true;
  showScreen();
  events = openEvents({ onEvent, onLost });
  if (document.hidden) store.suspend();
  else connect();
}

// 숨은 탭은 SSE 를 잡지 않는다. HTTP/1.1 은 호스트당 연결이 6개라 탭 여섯이면 조작까지 막힌다.
function connect() {
  if (document.hidden || !events) return;
  events.connect();
  // 로그인이 필요한지 곧 알게 된다. 그 전에 빈 화면이 번쩍이지 않게 잠깐 기다린다.
  if (shell.hidden) revealTimer = setTimeout(reveal, 500);
}

function onVisibility() {
  if (!events) return;
  endResume();
  if (document.hidden) {
    events.close();
    store.suspend();
    return;
  }
  resumeTimer = setTimeout(() => { endResume(); store.linkLost(); }, RESUME_GRACE_MS);
  connect();
}

function endResume() {
  clearTimeout(resumeTimer);
  resumeTimer = 0;
}

function onLost() {
  reveal();
  if (!resumeTimer) store.linkLost();
}

function reveal() {
  clearTimeout(revealTimer);
  shell.hidden = false;
}

function onEvent(event, data) {
  reveal();
  endResume();
  const finished = event === 'commission' && data.status !== 'running' && location.hash !== '#/add';
  store.applyEvent(event, data);
  if (finished) toast(data.message, data.status === 'succeeded' ? 'info' : 'error');
}

function noticeText() {
  if (store.getLink() === 'lost') return '서버와 연결이 끊겼습니다. 다시 연결하고 있습니다. 아래 상태는 지금과 다를 수 있습니다.';
  if (!store.getController().connected) return 'Matter 컨트롤러가 연결되어 있지 않습니다. 연결될 때까지 기기를 조작할 수 없습니다.';
  return '';
}

store.subscribe(() => {
  setText(notice, noticeText());
  const running = store.allCommissions().some((c) => c.status === 'running');
  document.querySelector('.tabs a[href="#/add"]').classList.toggle('running', running);
  screen?.render();
  renderSheet();
});
store.setCommandErrorHandler((device, err) => toast(device ? `${device.name}: ${err.message}` : err.message));
setUnauthorizedHandler(showLogin);

$('login-form').addEventListener('submit', (e) => {
  e.preventDefault();
  busy(e.submitter ?? e.target.querySelector('button'), async () => {
    loginError.textContent = '';
    try {
      await request('POST', '/api/login', { password: password.value });
      password.value = '';
      start();
    } catch (err) {
      loginError.textContent = err.message;
      password.select();
    }
  });
});

for (const link of document.querySelectorAll('.tabs a')) link.prepend(icon(link.dataset.icon));
addEventListener('hashchange', () => { if (screen) showScreen(); });

document.addEventListener('visibilitychange', onVisibility);
addEventListener('pageshow', (e) => { if (e.persisted) connect(); });
addEventListener('online', connect);

start();
