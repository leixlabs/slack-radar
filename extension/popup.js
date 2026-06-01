// popup.js — Slack Radar popup UI

const btn = document.getElementById('extractBtn');
const statusContent = document.getElementById('statusContent');

// --- Render ---

function formatTime(iso) {
  if (!iso) return '—';
  const d = new Date(iso);
  const pad = (n) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

function renderStatus(s) {
  if (!s || !s.lastSyncAt) {
    statusContent.innerHTML = '<div class="status-empty">No sync data yet</div>';
    return;
  }

  const outcomeClass = s.lastError ? 'error' : 'success';
  const outcomeText = s.lastError ? `Error: ${s.lastError}` : `${s.lastCount} messages saved`;

  statusContent.innerHTML = `
    <div class="status-row">
      <span class="status-label">Time</span>
      <span class="status-value">${formatTime(s.lastSyncAt)}</span>
    </div>
    <div class="status-row">
      <span class="status-label">Channel</span>
      <span class="status-value">${escapeHtml(s.lastChannel || '—')}</span>
    </div>
    <div class="status-row">
      <span class="status-label">Result</span>
      <span class="status-value ${outcomeClass}">${outcomeText}</span>
    </div>
  `;
}

function escapeHtml(str) {
  const div = document.createElement('div');
  div.textContent = str;
  return div.innerHTML;
}

// --- Load initial status ---

chrome.runtime.sendMessage({ action: 'getStatus' }, (response) => {
  if (chrome.runtime.lastError) {
    console.warn('[popup] getStatus error:', chrome.runtime.lastError.message);
    return;
  }
  renderStatus(response);
});

// --- Settings button ---

document.getElementById('settingsBtn').addEventListener('click', () => {
  chrome.runtime.openOptionsPage();
});

// --- Extract button ---

btn.addEventListener('click', () => {
  btn.disabled = true;
  btn.textContent = 'Extracting…';
  btn.classList.add('working');

  chrome.tabs.query({ active: true, currentWindow: true }, ([tab]) => {
    if (!tab?.id) {
      btn.disabled = false;
      btn.textContent = 'Extract Now';
      btn.classList.remove('working');
      return;
    }

    chrome.tabs.sendMessage(tab.id, { action: 'extract' })
      .catch((err) => {
        console.warn('[popup] extract failed:', err.message);
      })
      .finally(() => {
        // Poll for status update from background
        let attempts = 0;
        const poll = setInterval(() => {
          chrome.runtime.sendMessage({ action: 'getStatus' }, (s) => {
            attempts++;
            const isFresh = s?.lastSyncAt && (Date.now() - new Date(s.lastSyncAt).getTime() < 10000);
            if (isFresh || attempts >= 6) {
              clearInterval(poll);
              renderStatus(s);
              btn.disabled = false;
              btn.textContent = 'Extract Now';
              btn.classList.remove('working');
            }
          });
        }, 800);
      });
  });
});
