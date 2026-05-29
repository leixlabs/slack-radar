# Slack Content Extractor — Design Document

## Overview

A Chrome extension that passively extracts messages from the Slack web app (`app.slack.com`) and sends them to a local Go server for persistent storage in SQLite. No Slack API access required — all data is parsed directly from the rendered DOM.

The extension requires no user interaction beyond installation. It listens for URL changes and DOM mutations to detect new content, extracts visible messages, and upserts them to the server.

## Architecture

```
┌─────────────────────────────────────────────┐
│              Chrome Extension               │
│                                             │
│  ┌──────────────┐    ┌───────────────────┐  │
│  │Content Script │───▶│ Background Worker │  │
│  │(DOM parsing + │msg │(URL detection +   │  │
│  │ MutationObs)  │    │ HTTP to server)   │  │
│  └──────────────┘    └────────┬──────────┘  │
└───────────────────────────────┼──────────────┘
                                │ POST /api/slack
                                ▼
                    ┌───────────────────────┐
                    │     Go Server         │
                    │  (net/http + SQLite)  │
                    │  localhost:8080       │
                    └───────────────────────┘
```

- **Content Script** — injected into `app.slack.com/*`, parses the DOM and observes mutations
- **Background Service Worker** — detects URL changes via `chrome.webNavigation`, relays extracted data to the Go server via HTTP
- **Go Server** — receives message batches, upserts into SQLite

## Detection Strategy

All detection is DOM-driven. The URL only provides team/channel context.

### URL Format

```
https://app.slack.com/client/{teamID}/{targetID}
```

- `targetID` starting with `C` → channel
- `targetID` starting with `D` → DM
- Opening a thread panel does NOT change the URL

### Detection Triggers

| Scenario | Detection Method | What to Extract |
|----------|------------------|-----------------|
| Channel/DM switch | URL change (`onHistoryStateUpdated`) | All messages in `.p-view_contents--primary` |
| Thread panel opens | MutationObserver: `.p-flexpane` appears | Thread root + replies in flexpane |
| Thread panel closes | MutationObserver: `.p-flexpane` removed | Nothing (already saved) |
| Threads aggregation view | MutationObserver: `.p-threads_view` appears | All thread groups |
| New message arrives | MutationObserver on message list container | New `[data-qa="message_container"]` elements |

### Detection Flow

1. **URL change** → extract `teamID` and `channelID` from path → wait for message list to appear → extract all visible messages from primary pane
2. **DOM mutation** → watch for:
   - `.p-flexpane` appearing → thread panel opened → extract thread messages
   - `.p-threads_view` appearing → threads aggregation view → extract all thread groups
   - New `[data-qa="message_container"]` in existing containers → extract and send
3. **Debounce** mutations at 100ms to batch rapid DOM updates

## DOM Extraction Logic

### Selector Configuration

All CSS selectors are centralized in a single config object (`selectors.js`) for easy maintenance when Slack updates their DOM:

```js
const SELECTORS = {
  messageContainer: '[data-qa="message_container"]',
  msgTimestamp: 'data-msg-ts',
  channelId: 'data-msg-channel-id',
  senderButton: '[data-qa="message_sender_name"]',
  senderId: 'data-message-sender',
  messageText: '[data-qa="message-text"]',
  richTextFallback: '.c-message__message_blocks--rich_text',
  timestamp: 'a.c-timestamp',
  timestampData: 'data-ts',
  threadRoot: '.c-message_kit__thread_message--root',
  threadMessage: '.c-message_kit__thread_message',
  flexpane: '.p-flexpane',
  threadsView: '.p-threads_view',
  primaryPane: '.p-view_contents--primary',
  channelHeader: '[data-qa="channel_name"]',
  droppableThread: 'data-droppable-thread',
};
```

### Message Extraction (per `[data-qa="message_container"]`)

```
[data-qa="message_container"]
├── data-msg-ts               → msg_ts (message ID)
├── data-msg-channel-id       → channel_id
├── [data-qa="message_sender_name"]
│   ├── textContent            → sender_name
│   └── data-message-sender    → sender_id
├── a.c-timestamp
│   ├── data-ts                → timestamp (validation)
│   └── href                   → permalink
└── [data-qa="message-text"]
    └── innerText              → content (plain text)
```

### Thread Context Detection

- Message has class `c-message_kit__thread_message` → it's inside a thread view
- Also has `c-message_kit__thread_message--root` → thread root; its `msg_ts` = `thread_ts` for all replies
- Reply (no `--root`) → `thread_ts` = the root message's `msg_ts`

### Extraction by Page State

**Channel messages (primary pane):**
- Selector: `.p-view_contents--primary [data-qa="message_container"]`
- All messages: `thread_ts = null` (top-level)
- `channel_name` from channel header text

**Thread panel (flexpane):**
- Selector: `.p-flexpane [data-qa="message_container"]`
- First message with `.c-message_kit__thread_message--root` → root, its `msg_ts` becomes `thread_ts`
- All other messages → replies with that `thread_ts`

**Threads aggregation view:**
- Selector: `.p-threads_view [data-qa="message_container"]`
- Group by closest `[data-droppable-thread]` ancestor (format: `channelID-threadTimestamp`)
- Parse to get `channel_id` and `thread_ts` per group

### Important Behavior Note

In the channel view, a thread root message appears as a normal top-level message (`thread_ts = NULL`). Its replies are only captured when the user opens the thread panel. This means thread data is incrementally built as the user browses — the extension does not proactively open threads. When the thread panel opens, the root message is re-sent with `thread_ts = NULL` (upserted, no-op) and all replies are sent with `thread_ts` pointing to the root.

### Deduplication

Content script maintains a `Set<string>` of `channelID:msgTS` keys already sent in the current session. Only unsent messages are forwarded. The set clears on URL change.

## Data Model

Single SQLite table:

```sql
CREATE TABLE IF NOT EXISTS messages (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    team_id         TEXT NOT NULL,
    channel_id      TEXT NOT NULL,
    channel_name    TEXT,
    msg_ts          TEXT NOT NULL,
    thread_ts       TEXT,
    sender_id       TEXT,
    sender_name     TEXT,
    content         TEXT,
    permalink       TEXT,
    extracted_at    DATETIME DEFAULT CURRENT_TIMESTAMP,

    UNIQUE(channel_id, msg_ts)
);

CREATE INDEX IF NOT EXISTS idx_messages_channel ON messages(channel_id);
CREATE INDEX IF NOT EXISTS idx_messages_thread ON messages(channel_id, thread_ts);
```

### Thread Relationship Model

- Top-level channel message: `thread_ts = NULL`
- Thread root (message that has replies): `thread_ts = NULL`, other messages reference its `msg_ts` as their `thread_ts`
- Thread reply: `thread_ts = <root message's msg_ts>`

Example:

| channel_id | msg_ts | thread_ts | sender_name | content |
|---|---|---|---|---|
| C071RLTPC9X | 1780006835.617879 | NULL | Alexei Kiselev | "Hey @brendon.happ..." |
| C071RLTPC9X | 1780008420.123456 | 1780006835.617879 | Brendon Happ | "are we sure..." |
| C071RLTPC9X | 1780008540.789012 | 1780006835.617879 | Alexei Kiselev | "Not sure..." |
| C071RLTPC9X | 1780009787.081799 | NULL | Bot | "US to APAC..." |

To reconstruct a thread: `SELECT * FROM messages WHERE channel_id = ? AND (msg_ts = ? OR thread_ts = ?) ORDER BY msg_ts`

## Server API

### `POST /api/slack`

**Request:**

```json
{
  "team_id": "T049YN8AN",
  "channel_id": "C071RLTPC9X",
  "channel_name": "identity-eng-oncall",
  "messages": [
    {
      "msg_ts": "1780006835.617879",
      "thread_ts": null,
      "sender_id": "UM9DBR3UL",
      "sender_name": "Alexei Kiselev",
      "content": "Hey @brendon.happ can I have your view...",
      "permalink": "https://compass-tech.slack.com/archives/C071RLTPC9X/p1780006835617879"
    }
  ]
}
```

**Response:**

```json
{"upserted": 1}
```

**Behavior:**
- Upsert each message via `INSERT ... ON CONFLICT(channel_id, msg_ts) DO UPDATE SET ...`
- Updates: `content`, `sender_name`, `channel_name`, `permalink`, `extracted_at`
- `400 Bad Request` for malformed body
- `200 OK` with upsert count on success

### Server Stack

- `net/http` — no framework
- `modernc.org/sqlite` — pure Go SQLite driver (no CGO)
- Auto-creates DB file (`slack.db`) and table on startup
- Listens on `localhost:8080`

## Chrome Extension Manifest

```json
{
  "manifest_version": 3,
  "name": "Slack Content Extractor",
  "version": "1.0",
  "description": "Extracts Slack messages from web app for local storage",
  "permissions": ["webNavigation"],
  "host_permissions": ["https://app.slack.com/*"],
  "background": {
    "service_worker": "background.js"
  },
  "content_scripts": [
    {
      "matches": ["https://app.slack.com/*"],
      "js": ["selectors.js", "content.js"],
      "run_at": "document_idle"
    }
  ]
}
```

## Message Flow

```
content.js                    background.js               Go server
─────────                     ─────────────               ─────────
                              onHistoryStateUpdated
                         ◀──  fires on URL change
                         ──▶  sends "extract" to content

Parse DOM, extract msgs  ──▶
                              receives messages      ──▶  POST /api/slack
                                                     ◀──  200 OK {upserted: N}

MutationObserver fires
(new msg / flexpane open)
Parse new elements       ──▶
                              receives messages      ──▶  POST /api/slack
                                                     ◀──  200 OK {upserted: N}
```

## File Structure

```
slack-extractor/
├── extension/
│   ├── manifest.json
│   ├── background.js
│   ├── content.js
│   ├── selectors.js
│   └── __tests__/
│       ├── extractor.test.js
│       └── fixtures/
│           ├── channel.html
│           ├── threads.html
│           ├── channel-open-threads.html
│           └── channel-threads-2.html
├── server/
│   ├── main.go
│   ├── go.mod
│   └── go.sum
└── README.md
```

## Testing Strategy

HTML fixture-based unit tests for selector verification:

- The 4 HTML files from the current directory serve as test fixtures
- Jest/Vitest tests run the extraction functions against fixture HTML using jsdom
- Tests verify: "given this HTML fixture, extract N messages with expected fields"
- When Slack changes their DOM:
  1. Save new HTML from browser → replace fixture files
  2. Run tests → see which selectors broke
  3. Update `selectors.js` config → tests pass
- All selectors centralized in `selectors.js` — only this file needs updating when DOM changes
