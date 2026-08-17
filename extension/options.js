const DEFAULT_SERVER = 'http://localhost:8080';

const urlInput = document.getElementById('url');
const statusEl = document.getElementById('status');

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

document.getElementById('reset').addEventListener('click', () => {
  chrome.storage.local.set({ serverUrl: DEFAULT_SERVER, dryRun: false }, () => {
    urlInput.value = DEFAULT_SERVER;
    document.getElementById('dryRun').checked = false;
    statusEl.textContent = 'Reset';
    setTimeout(() => { statusEl.textContent = ''; }, 1500);
  });
});
