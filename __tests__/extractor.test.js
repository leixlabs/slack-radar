const fs = require('fs');
const path = require('path');
const { JSDOM } = require('jsdom');

const { extractMessage, extractMessagesFromContainer, extractVisibleMessages } = require('../radar-extension/content');

function loadFixture(name) {
  const html = fs.readFileSync(path.join(__dirname, 'fixtures', name), 'utf8');
  const dom = new JSDOM(html);
  return dom.window.document;
}

// ─── channel.html ────────────────────────────────────────────────────────────

describe('channel.html — primary pane', () => {
  let doc;
  beforeAll(() => { doc = loadFixture('channel.html'); });

  test('extracts 5 messages', () => {
    const pane = doc.querySelector('.p-view_contents--primary');
    const msgs = extractMessagesFromContainer(pane, 'primary');
    expect(msgs).toHaveLength(5);
  });

  test('all messages have thread_ts=null', () => {
    const pane = doc.querySelector('.p-view_contents--primary');
    const msgs = extractMessagesFromContainer(pane, 'primary');
    msgs.forEach(m => expect(m.thread_ts).toBeNull());
  });

  test('each message has required fields', () => {
    const pane = doc.querySelector('.p-view_contents--primary');
    const msgs = extractMessagesFromContainer(pane, 'primary');
    msgs.forEach(m => {
      expect(m.msg_ts).toMatch(/^\d+\.\d+$/);
      expect(m.channel_id).toMatch(/^C/);
    });
  });

  test('messages include sender_name and permalink', () => {
    const pane = doc.querySelector('.p-view_contents--primary');
    const msgs = extractMessagesFromContainer(pane, 'primary');
    const withSender = msgs.filter(m => m.sender_name);
    expect(withSender.length).toBeGreaterThan(0);
    const withPermalink = msgs.filter(m => m.permalink);
    expect(withPermalink.length).toBeGreaterThan(0);
  });
});

// ─── threads.html ─────────────────────────────────────────────────────────────

describe('threads.html — threads aggregation view', () => {
  let doc;
  beforeAll(() => { doc = loadFixture('threads.html'); });

  test('extracts 3 messages from threads view', () => {
    const tv = doc.querySelector('.p-threads_view');
    const msgs = extractMessagesFromContainer(tv, 'threadsView');
    expect(msgs).toHaveLength(3);
  });

  test('root message has thread_ts=null', () => {
    const tv = doc.querySelector('.p-threads_view');
    const msgs = extractMessagesFromContainer(tv, 'threadsView');
    const roots = msgs.filter(m => m.thread_ts === null);
    expect(roots).toHaveLength(1);
    expect(roots[0].msg_ts).toBe('1779681409.032319');
  });

  test('replies reference the root msg_ts as thread_ts', () => {
    const tv = doc.querySelector('.p-threads_view');
    const msgs = extractMessagesFromContainer(tv, 'threadsView');
    const replies = msgs.filter(m => m.thread_ts !== null);
    expect(replies.length).toBeGreaterThan(0);
    replies.forEach(m => expect(m.thread_ts).toBe('1779681409.032319'));
  });

  test('reply channel_id matches the droppable-thread channel', () => {
    const tv = doc.querySelector('.p-threads_view');
    const msgs = extractMessagesFromContainer(tv, 'threadsView');
    msgs.forEach(m => expect(m.channel_id).toBe('C08G884TEQ2'));
  });

  test('falls back to permalink thread_ts when droppable thread is missing', () => {
    const dom = new JSDOM(`
      <div class="p-threads_view">
        <div data-qa="message_container" data-msg-ts="1700000020.000001" data-msg-channel-id="C001">
          <button data-qa="message_sender_name" data-message-sender="U001">Lei Zhang</button>
          <a class="c-timestamp" href="https://example.slack.com/archives/C001/p1700000020000001?thread_ts=1700000000.000001&cid=C001"></a>
          <div data-qa="message-text">reply</div>
        </div>
      </div>
    `);
    const msgs = extractMessagesFromContainer(dom.window.document.querySelector('.p-threads_view'), 'threadsView');
    expect(msgs[0].thread_ts).toBe('1700000000.000001');
  });
});

// ─── channel-open-threads.html ───────────────────────────────────────────────

describe('channel-open-threads.html — primary pane + flexpane', () => {
  let doc;
  beforeAll(() => { doc = loadFixture('channel-open-threads.html'); });

  test('primary pane yields 3 top-level messages', () => {
    const pane = doc.querySelector('.p-view_contents--primary');
    const msgs = extractMessagesFromContainer(pane, 'primary');
    expect(msgs).toHaveLength(3);
    msgs.forEach(m => expect(m.thread_ts).toBeNull());
  });

  test('flexpane yields 5 compacted messages total', () => {
    const flexpane = doc.querySelector('.p-flexpane');
    const msgs = extractMessagesFromContainer(flexpane, 'flexpane');
    expect(msgs).toHaveLength(5);
  });

  test('flexpane first message is the thread root (thread_ts=null)', () => {
    const flexpane = doc.querySelector('.p-flexpane');
    const msgs = extractMessagesFromContainer(flexpane, 'flexpane');
    expect(msgs[0].thread_ts).toBeNull();
  });

  test('flexpane replies reference the root msg_ts', () => {
    const flexpane = doc.querySelector('.p-flexpane');
    const msgs = extractMessagesFromContainer(flexpane, 'flexpane');
    const rootTs = msgs[0].msg_ts;
    const replies = msgs.slice(1);
    expect(replies.length).toBeGreaterThan(0);
    replies.forEach(m => expect(m.thread_ts).toBe(rootTs));
  });

  test('compact flexpane messages merge into the previous sender message', () => {
    const flexpane = doc.querySelector('.p-flexpane');
    const msgs = extractMessagesFromContainer(flexpane, 'flexpane');
    const mergedMsg = msgs.find(m => m.msg_ts === '1780011997.223279');
    expect(msgs.find(m => m.msg_ts === '1780012010.998559')).toBeUndefined();
    expect(mergedMsg.sender_id).toBe('U074RUWV21L');
    expect(mergedMsg.sender_name).toBe('Joe Lambert');
    expect(mergedMsg.content).toContain('ah ok');
    expect(mergedMsg.content).toContain('never');
  });

  test('visible extraction includes the open flexpane thread', () => {
    const msgs = extractVisibleMessages(doc);
    const threadReplies = msgs.filter(m => m.thread_ts !== null);
    expect(msgs.length).toBeGreaterThan(3);
    expect(threadReplies.length).toBeGreaterThan(0);
  });
});

// ─── channel-threads-2.html ──────────────────────────────────────────────────

describe('channel-threads-2.html — primary pane + flexpane', () => {
  let doc;
  beforeAll(() => { doc = loadFixture('channel-threads-2.html'); });

  test('primary pane yields 5 top-level messages', () => {
    const pane = doc.querySelector('.p-view_contents--primary');
    const msgs = extractMessagesFromContainer(pane, 'primary');
    expect(msgs).toHaveLength(5);
    msgs.forEach(m => expect(m.thread_ts).toBeNull());
  });

  test('flexpane yields 4 messages', () => {
    const flexpane = doc.querySelector('.p-flexpane');
    const msgs = extractMessagesFromContainer(flexpane, 'flexpane');
    expect(msgs).toHaveLength(4);
  });

  test('flexpane root has thread_ts=null, replies reference root', () => {
    const flexpane = doc.querySelector('.p-flexpane');
    const msgs = extractMessagesFromContainer(flexpane, 'flexpane');
    expect(msgs[0].thread_ts).toBeNull();
    const rootTs = msgs[0].msg_ts;
    msgs.slice(1).forEach(m => expect(m.thread_ts).toBe(rootTs));
  });
});

// ─── extractMessage unit tests ───────────────────────────────────────────────

describe('extractMessage — missing fields', () => {
  test('returns null when msg_ts is absent', () => {
    const dom = new JSDOM(`
      <div data-qa="message_container" data-msg-channel-id="C123"></div>
    `);
    const el = dom.window.document.querySelector('[data-qa="message_container"]');
    expect(extractMessage(el)).toBeNull();
  });

  test('returns null when channel_id is absent', () => {
    const dom = new JSDOM(`
      <div data-qa="message_container" data-msg-ts="123.456"></div>
    `);
    const el = dom.window.document.querySelector('[data-qa="message_container"]');
    expect(extractMessage(el)).toBeNull();
  });

  test('returns partial message when optional fields are missing', () => {
    const dom = new JSDOM(`
      <div data-qa="message_container" data-msg-ts="1.1" data-msg-channel-id="C001"></div>
    `);
    const el = dom.window.document.querySelector('[data-qa="message_container"]');
    const msg = extractMessage(el);
    expect(msg).not.toBeNull();
    expect(msg.msg_ts).toBe('1.1');
    expect(msg.channel_id).toBe('C001');
    expect(msg.sender_name).toBeNull();
    expect(msg.permalink).toBeNull();
  });
});
