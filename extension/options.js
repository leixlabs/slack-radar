const DEFAULT_SERVER = 'http://localhost:8080';

const urlInput = document.getElementById('url');
const statusEl = document.getElementById('status');
const testBtn = document.getElementById('test');
const testResult = document.getElementById('testResult');

function currentServerUrl() {
  const raw = urlInput.value.trim();
  if (!raw) return null;
  try {
    return new URL(raw).href.replace(/\/+$/, '');
  } catch {
    return null;
  }
}

function showTestResult(ok, text) {
  testResult.className = ok ? 'ok' : 'fail';
  testResult.textContent = text;
}

chrome.storage.local.get({ serverUrl: DEFAULT_SERVER, dryRun: false }, (s) => {
  urlInput.value = s.serverUrl;
  document.getElementById('dryRun').checked = s.dryRun;
});

document.getElementById('save').addEventListener('click', () => {
  const raw = urlInput.value.trim();
  if (!raw) return;
  try { new URL(raw); } catch { statusEl.textContent = 'Invalid URL'; return; }
  chrome.storage.local.set({
    serverUrl: raw,
    dryRun: document.getElementById('dryRun').checked,
  }, () => {
    statusEl.textContent = 'Saved';
    setTimeout(() => { statusEl.textContent = ''; }, 1500);
  });
});

testBtn.addEventListener('click', async () => {
  const base = currentServerUrl();
  if (!base) {
    showTestResult(false, 'Invalid URL');
    return;
  }

  testBtn.disabled = true;
  showTestResult(true, 'Testing…');
  const started = performance.now();
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 8000);

  try {
    const res = await fetch(base + '/', { method: 'GET', signal: controller.signal, cache: 'no-store' });
    const ms = Math.round(performance.now() - started);
    if (res.ok) {
      showTestResult(true, `Reachable — HTTP ${res.status} in ${ms} ms`);
    } else {
      showTestResult(false, `Unreachable — HTTP ${res.status} ${res.statusText} in ${ms} ms`);
    }
  } catch (err) {
    const ms = Math.round(performance.now() - started);
    const reason = err.name === 'AbortError' ? 'timed out after 8s' : err.message;
    showTestResult(false, `Failed — ${reason} (${ms} ms)`);
  } finally {
    clearTimeout(timer);
    testBtn.disabled = false;
  }
});

document.getElementById('reset').addEventListener('click', () => {
  chrome.storage.local.set({ serverUrl: DEFAULT_SERVER, dryRun: false }, () => {
    urlInput.value = DEFAULT_SERVER;
    document.getElementById('dryRun').checked = false;
    testResult.textContent = '';
    testResult.className = '';
    statusEl.textContent = 'Reset';
    setTimeout(() => { statusEl.textContent = ''; }, 1500);
  });
});
