# Slack Content Extractor

Passively captures messages from the Slack web app and stores them in a local SQLite database. No Slack API access required — data is extracted directly from the rendered DOM.

## How it works

```
Chrome Extension (app.slack.com)
  ├── content.js   — DOM parsing & MutationObserver
  └── background.js — URL detection & HTTP relay
           │
           │ POST /api/slack
           ▼
     Go Server (localhost:8080)
           │
           ▼
       slack.db (SQLite)
```

## Setup

### 1. Start the Go server

```bash
cd server
go run main.go
```

The server creates `slack.db` on first run and listens on `http://localhost:8080`.

### 2. Load the Chrome extension

1. Open `chrome://extensions`
2. Enable **Developer mode**
3. Click **Load unpacked** → select the `extension/` directory
4. Navigate to `https://app.slack.com` — the extension activates automatically

## Testing the extractor

```bash
npm install
npm test
```

Tests run the DOM extraction functions against the HTML fixture files in `extension/__tests__/fixtures/` using Jest and jsdom.

### Updating selectors when Slack changes their DOM

1. Save new HTML from the browser → replace files in `extension/__tests__/fixtures/`
2. `npm test` — failing tests show which selectors broke
3. Update `extension/selectors.js` — tests pass again

## Data

Messages are stored in `server/slack.db`:

```sql
SELECT sender_name, content, msg_ts, thread_ts
FROM messages
WHERE channel_id = 'C071RLTPC9X'
ORDER BY msg_ts;
```

To reconstruct a thread:

```sql
SELECT * FROM messages
WHERE channel_id = ? AND (msg_ts = ? OR thread_ts = ?)
ORDER BY msg_ts;
```

## Read APIs

### JSON

```bash
curl 'http://localhost:8080/api/read?channel=identity-apac-team-only&sender=Lei&from=2026-05-22&to=2026-05-29'
```

Supported query parameters can be combined with AND semantics:

- `channel`, `channel_id`, or `channel_name`: exact channel ID/name match
- `sender`: prefix match against `sender_name` or `sender_id`
- `q`, `search`, or `keyword`: keyword search on message content (case-insensitive substring; whitespace-separated terms are ANDed, `"quoted phrase"` kept together). Without `from`/`to`, a search covers all history rather than the default last 7 days
- `from`, `since`, or `start`: start time
- `to`, `until`, or `end`: end time
- `limit`: max rows, defaults to `1000`

Time values accept Slack timestamps, Unix seconds/milliseconds, RFC3339, or `YYYY-MM-DD`.

### HTML

```bash
curl 'http://localhost:8080/api/read/html'
curl 'http://localhost:8080/api/read/html?channel=identity-apac-team-only&sender=Lei'
curl 'http://localhost:8080/api/read/html?from=2026-05-22&to=2026-05-29'
```

`/api/read/html` defaults to the latest 7 days when no time range is provided. Output is a styled HTML page grouped by channel and thread, with an interactive outline sidebar.

### Markdown

```bash
curl 'http://localhost:8080/api/read/md'
curl 'http://localhost:8080/api/read/md?channel=identity-apac-team-only&sender=Lei'
```

`/api/read/md` returns markdown output. Same defaults and grouping as `/api/read/html`.

### Thread by URL or ID

```bash
# Query by Slack archive URL
curl 'http://localhost:8080/api/thread/md?url=https://compass-tech.slack.com/archives/CDA9DNYEP/p1780603701988869'

# Query by channel + thread_ts
curl 'http://localhost:8080/api/thread/md?channel=CDA9DNYEP&thread_ts=1780603701.988869'
```

`/api/thread/md` returns the full thread (root message + all replies) as markdown, ordered chronologically. Supports query by Slack archive URL (`?url=`) or by `?channel=` + `?thread_ts=`. The `p`-prefixed timestamp in Slack URLs is auto-normalised.
