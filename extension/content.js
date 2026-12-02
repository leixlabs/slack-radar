/* global SELECTORS, chrome */

if (typeof require !== 'undefined' && typeof SELECTORS === 'undefined') {
  var SELECTORS = require('./selectors');
}

// --- Extraction ---

function extractMessage(el, senderFallback = null) {
  const msgTs = el.getAttribute(SELECTORS.msgTimestamp);
  const channelId = el.getAttribute(SELECTORS.channelId);
  if (!msgTs || !channelId) return null;

  const senderEl = el.querySelector(SELECTORS.senderButton);
  const senderName = senderEl
    ? senderEl.textContent.trim()
    : senderFallback?.sender_name || null;
  const senderId = senderEl
    ? senderEl.getAttribute(SELECTORS.senderId)
    : senderFallback?.sender_id || null;

  const textEl =
    el.querySelector(SELECTORS.messageText) ||
    el.querySelector(SELECTORS.richTextFallback);
  const content = textEl
    ? (textEl.innerText !== undefined ? textEl.innerText : textEl.textContent).trim()
    : null;

  const tsEl = el.querySelector(SELECTORS.timestamp);
  const permalink = tsEl ? tsEl.getAttribute('href') : null;

  return { msg_ts: msgTs, channel_id: channelId, sender_id: senderId, sender_name: senderName, content, permalink };
}

function extractMessagesFromContainer(container, scope) {
  if (!container) return [];
  console.log('[Slack Extractor] extracting from', scope, 'container');
  const els = Array.from(container.querySelectorAll(SELECTORS.messageContainer));
  const messages = [];
  let lastSender = null;

  function extractWithSender(el) {
    const isCompact = !el.querySelector(SELECTORS.senderButton);
    const msg = extractMessage(el, lastSender);
    if (msg) msg._is_compact = isCompact;
    if (msg?.sender_id || msg?.sender_name) {
      lastSender = {
        sender_id: msg.sender_id,
        sender_name: msg.sender_name,
      };
    }
    return msg;
  }

  if (scope === 'flexpane') {
    let rootTs = null;
    for (const el of els) {
      const isRoot = el.classList.contains('c-message_kit__thread_message--root');
      const msg = extractWithSender(el);
      if (!msg) continue;
      if (isRoot) {
        rootTs = msg.msg_ts;
        msg.thread_ts = null;
      } else {
        msg.thread_ts = rootTs;
      }
      applyThreadTsFallback(msg);
      messages.push(msg);
    }
  } else if (scope === 'unreadsView') {
    for (const el of els) {
      const msg = extractWithSender(el);
      if (!msg) continue;
      msg.thread_ts = null;
      applyThreadTsFallback(msg);
      messages.push(msg);
    }
  } else if (scope === 'threadsView') {
    for (const el of els) {
      const msg = extractWithSender(el);
      if (!msg) continue;
      const isRoot = el.classList.contains('c-message_kit__thread_message--root');
      if (isRoot) {
        msg.thread_ts = null;
      } else {
        const droppable = el.closest(`[${SELECTORS.droppableThread}]`);
        if (droppable) {
          const val = droppable.getAttribute(SELECTORS.droppableThread);
          const dash = val.indexOf('-');
          msg.thread_ts = dash !== -1 ? val.slice(dash + 1) : null;
        } else {
          msg.thread_ts = null;
        }
      }
      applyThreadTsFallback(msg);
      messages.push(msg);
    }
  } else {
    for (const el of els) {
      const msg = extractWithSender(el);
      if (!msg) continue;
      msg.thread_ts = null;
      messages.push(msg);
    }
  }

  const compacted = compactAdjacentMessages(messages);
  console.log('[Slack Extractor] extracted', compacted.length, 'messages from', scope);
  return compacted;
}

function applyThreadTsFallback(msg) {
  if (msg.thread_ts || !msg.permalink) return;
  const threadTs = threadTsFromPermalink(msg.permalink);
  if (threadTs) msg.thread_ts = threadTs;
}

function threadTsFromPermalink(permalink) {
  try {
    return new URL(permalink).searchParams.get('thread_ts') || null;
  } catch (_) {
    return null;
  }
}

function compactAdjacentMessages(messages) {
  const compacted = [];
  for (const msg of messages) {
    const prev = compacted[compacted.length - 1];
    if (prev && canCompactIntoPrevious(prev, msg)) {
      prev.content = [prev.content, msg.content].filter(Boolean).join('\n');
      continue;
    }
    delete msg._is_compact;
    compacted.push(msg);
  }
  return compacted;
}

function canCompactIntoPrevious(prev, msg) {
  return Boolean(
    msg._is_compact &&
    prev.channel_id === msg.channel_id &&
    prev.thread_ts === msg.thread_ts &&
    prev.sender_id === msg.sender_id &&
    prev.sender_name === msg.sender_name,
  );
}

// Unreads view: map channel_id -> real channel name from the section headers.
function extractUnreadsChannelNames(root = document) {
  const names = {};
  root.querySelectorAll(SELECTORS.unreadsHeaderChannel).forEach((ent) => {
    const id = ent.getAttribute('data-channel-id');
    const name = ent.querySelector(SELECTORS.inlineChannelName)?.textContent.trim();
    if (id && name) names[id] = name;
  });
  return names;
}

function extractVisibleMessages(root = document) {
  const messages = [];
  const primaryPane = root.querySelector(SELECTORS.primaryPane);
  const isAggregate = primaryPane &&
    (primaryPane.querySelector(SELECTORS.threadsView) || primaryPane.querySelector(SELECTORS.unreadsView));
  if (primaryPane && !isAggregate) {
    messages.push(...extractMessagesFromContainer(primaryPane, 'primary'));
  }

  root.querySelectorAll(SELECTORS.flexpane).forEach((flexpane) => {
    messages.push(...extractMessagesFromContainer(flexpane, 'flexpane'));
  });

  root.querySelectorAll(SELECTORS.unreadsView).forEach((unreadsView) => {
    messages.push(...extractMessagesFromContainer(unreadsView, 'unreadsView'));
  });

  root.querySelectorAll(SELECTORS.threadsView).forEach((threadsView) => {
    messages.push(...extractMessagesFromContainer(threadsView, 'threadsView'));
  });

  return messages;
}

function buildDomDebugSnapshot(root = document) {
  const describeMessage = (el) => ({
    tag: el.tagName,
    className: el.className?.toString?.() || '',
    msgTs: el.getAttribute(SELECTORS.msgTimestamp),
    channelId: el.getAttribute(SELECTORS.channelId),
    hasSender: Boolean(el.querySelector(SELECTORS.senderButton)),
    senderName: el.querySelector(SELECTORS.senderButton)?.textContent.trim() || null,
    isThreadRoot: el.classList.contains('c-message_kit__thread_message--root'),
    virtualItemId: el.closest('[data-qa="virtual-list-item"]')?.id || null,
    parentDataQa: el.parentElement?.getAttribute('data-qa') || null,
    parentClassName: el.parentElement?.className?.toString?.() || '',
  });

  const describeSurface = (name, el) => ({
    name,
    exists: Boolean(el),
    tag: el?.tagName || null,
    className: el?.className?.toString?.() || null,
    dataQa: el?.getAttribute?.('data-qa') || null,
    virtualListItems: el?.querySelectorAll?.('[data-qa="virtual-list-item"]').length || 0,
    messageContainers: el?.querySelectorAll?.(SELECTORS.messageContainer).length || 0,
    messages: Array.from(el?.querySelectorAll?.(SELECTORS.messageContainer) || []).map(describeMessage),
  });

  return {
    capturedAt: new Date().toISOString(),
    url: window.location.href,
    pathname: window.location.pathname,
    title: document.title,
    surfaces: [
      describeSurface('primary', root.querySelector(SELECTORS.primaryPane)),
      ...Array.from(root.querySelectorAll(SELECTORS.flexpane)).map((el, i) => describeSurface(`flexpane-${i}`, el)),
      ...Array.from(root.querySelectorAll(SELECTORS.threadsView)).map((el, i) => describeSurface(`threadsView-${i}`, el)),
    ],
  };
}

// --- State ---

let sentMessages = new Map();
let teamId = null;
let channelId = null;
let channelName = null;
let unreadsChannelNames = {};

function parseUrl() {
  // Only match explicit channel/DM IDs (C.../D...); skip /threads and other views
  const m = window.location.pathname.match(/\/client\/([^/]+)\/([CD][^/]*)/);
  if (m) {
    teamId = m[1];
    channelId = m[2];
    return true;
  }
  // Still capture teamId for context
  const tm = window.location.pathname.match(/\/client\/([^/]+)/);
  if (tm) teamId = tm[1];
  channelId = null;
  return false;
}

function getChannelName() {
  const el = document.querySelector(SELECTORS.channelHeader);
  return el ? el.textContent.trim() : null;
}

function sendMessages(messages) {
  if (!messages.length) return;
  const fresh = messages.filter(m => {
    const key = `${m.channel_id}:${m.msg_ts}`;
    const signature = JSON.stringify({
      thread_ts: m.thread_ts,
      sender_id: m.sender_id,
      sender_name: m.sender_name,
      content: m.content,
      permalink: m.permalink,
    });
    if (sentMessages.get(key) === signature) return false;
    sentMessages.set(key, signature);
    return true;
  });
  console.log('[Slack Extractor] sendMessages:', messages.length, 'total,', fresh.length, 'new');
  if (!fresh.length) return;

  // Group by channel_id so cross-channel views (e.g. Threads) work correctly.
  // When the URL doesn't contain a channel ID, we use each message's own
  // channel_id from the DOM attribute.
  const groups = new Map();
  for (const m of fresh) {
    const gid = m.channel_id || channelId;
    if (!gid) continue;
    if (!groups.has(gid)) groups.set(gid, []);
    groups.get(gid).push(m);
  }

  for (const [gid, msgs] of groups) {
    chrome.runtime.sendMessage({
      action: 'save',
      team_id: teamId,
      channel_id: gid,
      channel_name: unreadsChannelNames[gid] || (gid === channelId ? channelName : null) || null,
      messages: msgs,
    });
  }
}

function waitForEl(selector, cb, timeout = 5000) {
  const el = document.querySelector(selector);
  if (el) { console.log('[Slack Extractor] waitForEl: found immediately', selector); cb(el); return; }
  console.log('[Slack Extractor] waitForEl: waiting for', selector);
  const start = Date.now();
  const observer = new MutationObserver(() => {
    const found = document.querySelector(selector);
    if (found) { console.log('[Slack Extractor] waitForEl: found', selector); observer.disconnect(); cb(found); }
    else if (Date.now() - start > timeout) { console.log('[Slack Extractor] waitForEl: timeout', selector); observer.disconnect(); }
  });
  observer.observe(document.body, { childList: true, subtree: true });
}

function debounce(fn, ms) {
  let t;
  return (...args) => { clearTimeout(t); t = setTimeout(() => fn(...args), ms); };
}

function nodeContainsMessageContainer(node) {
  return Boolean(
    node.matches?.(SELECTORS.messageContainer) ||
    node.querySelector?.(SELECTORS.messageContainer),
  );
}

// --- Runtime (browser only) ---

if (typeof chrome !== 'undefined' && chrome.runtime) {
  function scanVisibleMessages() {
    parseUrl();
    channelName = getChannelName();
    unreadsChannelNames = extractUnreadsChannelNames(document);
    sendMessages(extractVisibleMessages(document));
  }

  function scheduleVisibleScans(delays = [0]) {
    delays.forEach((delay) => {
      window.setTimeout(scanVisibleMessages, delay);
    });
  }

  chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
    if (msg.action === 'debugDom') {
      sendResponse(buildDomDebugSnapshot(document));
      return true;
    }
    if (msg.action !== 'extract') return;
    console.log('[Slack Extractor] received extract message');
    sentMessages.clear();
    const hasChannel = parseUrl();
    channelName = getChannelName();
    console.log('[Slack Extractor] parseUrl:', { teamId, channelId, channelName, hasChannel });

    if (!hasChannel && !document.querySelector(SELECTORS.threadsView) &&
        !document.querySelector(SELECTORS.unreadsView)) return;

    waitForEl(SELECTORS.primaryPane, () => {
      scanVisibleMessages();
    });
  });

  function isInContentEditable(node) {
    return node.closest && node.closest('[contenteditable="true"]') !== null;
  }

  const handleMutations = debounce((mutations) => {
    let shouldScanVisible = false;
    for (const mutation of mutations) {
      for (const node of mutation.addedNodes) {
        if (node.nodeType !== 1) continue;
        // Skip nodes inside the message input area — constant DOM churn from typing
        if (isInContentEditable(node)) continue;

        // Flexpane appeared
        if (node.matches?.(SELECTORS.flexpane) || node.querySelector?.(SELECTORS.flexpane)) {
          shouldScanVisible = true;
          scheduleVisibleScans([250, 750, 1500]);
        }

        // Threads aggregation view appeared
        if (node.matches?.(SELECTORS.threadsView) || node.querySelector?.(SELECTORS.threadsView)) {
          shouldScanVisible = true;
          scheduleVisibleScans([250, 750, 1500]);
        }

        // Unreads aggregation view appeared
        if (node.matches?.(SELECTORS.unreadsView) || node.querySelector?.(SELECTORS.unreadsView)) {
          shouldScanVisible = true;
          scheduleVisibleScans([250, 750, 1500]);
        }

        // Slack often adds a virtual-list item that contains the message container.
        if (nodeContainsMessageContainer(node)) {
          shouldScanVisible = true;
        }
      }
    }
    if (shouldScanVisible) {
      scanVisibleMessages();
    }
  }, 100);

  const observer = new MutationObserver(handleMutations);
  observer.observe(document.body, { childList: true, subtree: true });
}

if (typeof module !== 'undefined') {
  module.exports = { extractMessage, extractMessagesFromContainer, extractVisibleMessages, extractUnreadsChannelNames, nodeContainsMessageContainer, buildDomDebugSnapshot };
}
