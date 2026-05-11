// Minimal chat UI: POST /chat with SSE response. Session ID persists in
// localStorage so a refresh resumes the conversation.

const log = document.getElementById('log');
const form = document.getElementById('form');
const input = document.getElementById('input');
const sendBtn = document.getElementById('send');
const banner = document.getElementById('banner');
const resetBtn = document.getElementById('reset');

const SESSION_KEY = 'travel_assistant_session_id';

function getSessionId() {
  return localStorage.getItem(SESSION_KEY) || '';
}

function setSessionId(id) {
  if (id) localStorage.setItem(SESSION_KEY, id);
}

function clearSessionId() {
  localStorage.removeItem(SESSION_KEY);
}

function appendMessage(role, text) {
  const div = document.createElement('div');
  div.className = 'msg ' + role;
  div.textContent = text;
  log.appendChild(div);
  log.scrollTop = log.scrollHeight;
  return div;
}

function appendTool(_name, _status) {
  // Intentionally a no-op: the SSE `tool` events still flow (useful for
  // server-side observability and tests) but the UI no longer renders them.
  // To re-enable, mirror the previous implementation:
  //   const div = document.createElement('div');
  //   div.className = 'tool';
  //   div.textContent = `🔧 ${name} (${status})`;
  //   log.appendChild(div);
  //   log.scrollTop = log.scrollHeight;
}

function showEscalated(reason) {
  banner.textContent = 'This conversation has been escalated to a human travel agent' +
    (reason ? ` (${reason})` : '') + '.';
  banner.style.display = 'block';
  banner.style.background = '#b45309';
}

async function checkDemoMode() {
  try {
    const res = await fetch('/health');
    if (!res.ok) return;
    const data = await res.json();
    if (data.demo_mode) {
      banner.textContent = 'DEMO MODE — no Anthropic API key configured. ' +
        'Tools, FAQ retrieval, SSE streaming, and bookings all work; assistant replies are scripted.';
      banner.style.background = '#1e40af';
      banner.style.display = 'block';
    }
  } catch (_) {
    /* ignore */
  }
}

async function loadHistory() {
  const id = getSessionId();
  if (!id) return;
  try {
    const res = await fetch(`/sessions/${id}/messages`);
    if (!res.ok) {
      clearSessionId();
      return;
    }
    const data = await res.json();
    for (const m of data.messages) {
      appendMessage(m.role, m.text);
    }
    if (data.escalated) showEscalated('');
  } catch (e) {
    console.warn('history fetch failed', e);
  }
}

resetBtn.addEventListener('click', () => {
  clearSessionId();
  log.innerHTML = '';
  banner.style.display = 'none';
});

form.addEventListener('submit', async (e) => {
  e.preventDefault();
  const text = input.value.trim();
  if (!text) return;
  input.value = '';
  sendBtn.disabled = true;

  appendMessage('user', text);
  const asstDiv = appendMessage('assistant', '');

  try {
    const res = await fetch('/chat', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ session_id: getSessionId(), message: text }),
    });
    if (!res.ok) {
      asstDiv.textContent = `Error: ${res.status} ${res.statusText}`;
      sendBtn.disabled = false;
      return;
    }

    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buf = '';

    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      buf += decoder.decode(value, { stream: true });

      // Split into SSE event blocks separated by blank lines.
      const blocks = buf.split('\n\n');
      buf = blocks.pop();
      for (const block of blocks) {
        const ev = parseSSE(block);
        if (!ev) continue;
        if (ev.event === 'session') {
          setSessionId(ev.data.session_id);
        } else if (ev.event === 'delta') {
          asstDiv.textContent += ev.data.text;
          log.scrollTop = log.scrollHeight;
        } else if (ev.event === 'tool') {
          appendTool(ev.data.name, ev.data.status);
        } else if (ev.event === 'escalated') {
          showEscalated(ev.data.reason || '');
        } else if (ev.event === 'error') {
          appendMessage('system', 'Error: ' + (ev.data.message || 'unknown'));
        } else if (ev.event === 'done') {
          /* finished */
        }
      }
    }
  } catch (err) {
    asstDiv.textContent = 'Network error: ' + err.message;
  } finally {
    sendBtn.disabled = false;
  }
});

function parseSSE(block) {
  let event = 'message';
  let data = '';
  for (const line of block.split('\n')) {
    if (line.startsWith('event:')) event = line.slice(6).trim();
    else if (line.startsWith('data:')) data += line.slice(5).trim();
  }
  if (!data) return null;
  try {
    return { event, data: JSON.parse(data) };
  } catch {
    return { event, data: { text: data } };
  }
}

input.addEventListener('keydown', (e) => {
  if (e.key === 'Enter' && !e.shiftKey) {
    e.preventDefault();
    form.requestSubmit();
  }
});

checkDemoMode();
loadHistory();
