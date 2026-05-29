const DEFAULT_SERVER = 'http://localhost:8080';

function getSettings() {
  return chrome.storage.local.get({ serverUrl: DEFAULT_SERVER, dryRun: false }).then((s) => ({
    url: `${s.serverUrl.replace(/\/+$/, '')}/api/slack`,
    debugUrl: `${s.serverUrl.replace(/\/+$/, '')}/api/debug-dom`,
    dryRun: s.dryRun,
  }));
}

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

chrome.action.onClicked.addListener((tab) => {
  console.log('[Slack Extractor] icon clicked, sending extract to tab', tab.id, tab.url);
  chrome.tabs.sendMessage(tab.id, { action: 'extract' }).catch((err) => {
    console.warn('[Slack Extractor] failed to send extract:', err.message);
  });
});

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
        .then((data) => console.log('[Slack Extractor] DOM debug dumped:', data))
        .catch((err) => console.warn('[Slack Extractor] failed to dump DOM debug:', err.message));
    });
  }
});

chrome.webNavigation.onHistoryStateUpdated.addListener(
  (details) => {
    console.log('[Slack Extractor] navigation detected:', details.url);
    chrome.tabs.sendMessage(details.tabId, { action: 'extract' }).catch(() => {});
  },
  { url: [{ hostSuffix: 'app.slack.com' }] },
);

chrome.runtime.onMessage.addListener((request) => {
  if (request.action !== 'save') return;
  const { team_id, channel_id, channel_name, messages } = request;
  console.log('[Slack Extractor] received save request:', { team_id, channel_id, channel_name, count: messages?.length });
  if (!team_id || !messages?.length) return;

  getSettings().then(({ url, dryRun }) => {
    if (dryRun) {
      console.log('[Slack Extractor] dry-run — would send:', { team_id, channel_id, channel_name, messages });
      return;
    }
    console.log('[Slack Extractor] sending to server:', url);
    fetch(url, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ team_id, channel_id, channel_name, messages }),
    })
      .then((r) => r.json())
      .then((data) => console.log('[Slack Extractor] saved:', data))
      .catch((err) => console.error('[Slack Extractor] server error:', err));
  });
});
