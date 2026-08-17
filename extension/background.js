const DEFAULT_SERVER = 'http://localhost:8080';

// --- Status tracking (persisted to storage so popup reads survive restarts) ---

const STATUS_KEY = 'lastSyncStatus';

async function getStatus() {
  const s = await chrome.storage.local.get(STATUS_KEY);
  return s[STATUS_KEY] || null;
}

async function updateStatus(partial) {
  const current = await getStatus();
  const next = { ...(current || {}), ...partial, lastSyncAt: new Date().toISOString() };
  await chrome.storage.local.set({ [STATUS_KEY]: next });
  return next;
}

// --- Settings ---

function getSettings() {
  return chrome.storage.local.get({ serverUrl: DEFAULT_SERVER, dryRun: false }).then((s) => ({
    url: `${s.serverUrl.replace(/\/+$/, '')}/api/slack`,
    debugUrl: `${s.serverUrl.replace(/\/+$/, '')}/api/debug-dom`,
    dryRun: s.dryRun,
  }));
}

// --- Context menus ---

function ensureActionContextMenu() {
  chrome.contextMenus.removeAll(() => {
    chrome.contextMenus.create({
      id: 'open-settings',
      title: 'Settings',
      contexts: ['action'],
    });
    chrome.contextMenus.create({
      id: 'dump-dom-structure',
      title: 'Dump DOM structure',
      contexts: ['action'],
    });
  });
}

// Note: chrome.action.onClicked is NOT registered — clicking the icon opens
// popup.html instead (set via default_popup in manifest.json).
// The popup sends { action: 'extract' } to the active tab when the user
// clicks the "Extract Now" button. Navigation-triggered extraction and
// MutationObserver-driven extraction in content.js still run automatically.

chrome.runtime.onInstalled.addListener(ensureActionContextMenu);
chrome.runtime.onStartup.addListener(ensureActionContextMenu);
ensureActionContextMenu();

chrome.contextMenus.onClicked.addListener((info) => {
  if (info.menuItemId === 'open-settings') {
    chrome.runtime.openOptionsPage();
    return;
  }

  if (info.menuItemId === 'dump-dom-structure') {
    chrome.tabs.query({ active: true, currentWindow: true }).then(([tab]) => {
      if (!tab?.id) return;
      chrome.tabs.sendMessage(tab.id, { action: 'debugDom' }).then((snapshot) => {
        return getSettings().then(({ debugUrl }) => fetch(debugUrl, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(snapshot),
        }));
      }).then((r) => r?.json?.())
        .then((data) => console.log('[Slack Radar] DOM debug dumped:', data))
        .catch((err) => console.warn('[Slack Radar] failed to dump DOM debug:', err.message));
    });
  }
});

// --- Navigation-triggered extraction ---

chrome.webNavigation.onHistoryStateUpdated.addListener(
  (details) => {
    console.log('[Slack Radar] navigation detected:', details.url);
    chrome.tabs.sendMessage(details.tabId, { action: 'extract' }).catch(() => {});
  },
  { url: [{ hostSuffix: 'app.slack.com' }] },
);

// --- Message handlers ---

chrome.runtime.onMessage.addListener((request, sender, sendResponse) => {
  // Popup polling for status
  if (request.action === 'getStatus') {
    getStatus().then((status) => sendResponse(status));
    return true; // keep channel open for async response
  }

  // Content script sending extracted messages to background
  if (request.action === 'save') {
    const { team_id, channel_id, channel_name, messages } = request;
    console.log('[Slack Radar] received save request:', { team_id, channel_id, channel_name, count: messages?.length });
    if (!team_id || !messages?.length) return;

    getSettings().then(({ url, dryRun }) => {
      if (dryRun) {
        console.log('[Slack Radar] dry-run — would send:', { team_id, channel_id, channel_name, count: messages.length });
        updateStatus({
          lastChannel: channel_name || channel_id,
          lastCount: messages.length,
          lastError: null,
        });
        return;
      }
      console.log('[Slack Radar] sending to server:', url);
      fetch(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ team_id, channel_id, channel_name, messages }),
      })
        .then(async (r) => {
          const text = await r.text();
          if (!r.ok) {
            throw new Error(`Server ${r.status}: ${text.slice(0, 200)}`);
          }
          return JSON.parse(text);
        })
        .then((data) => {
          console.log('[Slack Radar] saved:', data);
          updateStatus({
            lastChannel: channel_name || channel_id,
            lastCount: messages.length,
            lastError: null,
          });
        })
        .catch((err) => {
          console.error('[Slack Radar] server error:', err);
          updateStatus({
            lastChannel: channel_name || channel_id,
            lastCount: messages.length,
            lastError: err.message,
          });
        });
    });
  }
});
