// 서버와 주고받는 일만 한다. 화면과 상태는 모른다.

export class ApiError extends Error {
  constructor(message, status) {
    super(message);
    this.status = status;
  }
}

let onUnauthorized = () => {};
export function setUnauthorizedHandler(fn) { onUnauthorized = fn; }

const REQUEST_TIMEOUT_MS = 20_000;

export async function request(method, path, body) {
  let res;
  try {
    res = await fetch(path, {
      method,
      headers: body === undefined ? {} : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
      cache: 'no-store',
      signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
    });
  } catch (err) {
    throw new ApiError(err.name === 'TimeoutError'
      ? '서버가 제시간에 응답하지 않았습니다'
      : '서버에 연결할 수 없습니다', 0);
  }
  const data = await res.json().catch(() => null);
  if (res.ok) return data;
  if (res.status === 401 && path !== '/api/login') onUnauthorized();
  throw new ApiError(data?.message || `요청이 실패했습니다 (${res.status})`, res.status);
}

// 서버는 15초마다 ping 을 보낸다. 두 번 넘게 놓치면 끊긴 것으로 본다.
const SILENCE_LIMIT_MS = 35_000;

// EventSource 대신 fetch 로 SSE 를 읽는다. 401 을 구분할 수 있고,
// ping 주석도 보이므로 조용히 죽은 연결을 알아챈다.
// connect 는 언제 불러도 새로 붙고, close 뒤에도 다시 부를 수 있다.
export function openEvents({ onEvent, onLost }) {
  let current = null;
  let retryTimer = 0;
  let failures = 0;

  async function open() {
    clearTimeout(retryTimer);
    current?.abort();
    const attempt = current = new AbortController();
    let watchdog = 0;
    const alive = () => {
      clearTimeout(watchdog);
      watchdog = setTimeout(() => attempt.abort(), SILENCE_LIMIT_MS);
    };
    alive();
    try {
      const res = await fetch('/api/events', {
        headers: { Accept: 'text/event-stream' },
        cache: 'no-store',
        signal: attempt.signal,
      });
      if (res.status === 401) {
        if (attempt === current) onUnauthorized();
        return;
      }
      if (res.ok) {
        for await (const { event, data } of parseEvents(res.body, alive)) {
          if (attempt !== current) return;
          failures = 0;
          onEvent(event, JSON.parse(data));
        }
      }
    } catch (err) {
      if (err instanceof SyntaxError) console.error('SSE 데이터를 읽지 못했습니다', err);
    } finally {
      clearTimeout(watchdog);
      attempt.abort();
    }
    if (attempt !== current) return;
    onLost();
    retryTimer = setTimeout(open, Math.min(1000 * 2 ** failures++, 10_000));
  }

  return {
    connect() { failures = 0; open(); },
    close() {
      clearTimeout(retryTimer);
      const attempt = current;
      current = null;
      attempt?.abort();
    },
  };
}

async function* parseEvents(body, onBytes) {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  for (;;) {
    const { done, value } = await reader.read();
    if (done) return;
    onBytes();
    buffer = (buffer + decoder.decode(value, { stream: true })).replaceAll('\r\n', '\n');
    const blocks = buffer.split('\n\n');
    buffer = blocks.pop();
    for (const block of blocks) {
      let event = 'message';
      const data = [];
      for (const line of block.split('\n')) {
        if (line.startsWith('event:')) event = line.slice(6).trim();
        else if (line.startsWith('data:')) data.push(line.slice(5).replace(/^ /, ''));
      }
      if (data.length) yield { event, data: data.join('\n') };
    }
  }
}
