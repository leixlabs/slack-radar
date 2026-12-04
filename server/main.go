package main

import (
	"bytes"
	"database/sql"
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS messages (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    team_id      TEXT NOT NULL,
    channel_id   TEXT NOT NULL,
    channel_name TEXT,
    msg_ts       TEXT NOT NULL,
    thread_ts    TEXT,
    sender_id    TEXT,
    sender_name  TEXT,
    content      TEXT,
    permalink    TEXT,
    extracted_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(channel_id, msg_ts)
);
CREATE INDEX IF NOT EXISTS idx_messages_channel ON messages(channel_id);
CREATE INDEX IF NOT EXISTS idx_messages_thread  ON messages(channel_id, thread_ts);
CREATE INDEX IF NOT EXISTS idx_messages_sender  ON messages(sender_name);
CREATE INDEX IF NOT EXISTS idx_messages_ts      ON messages(msg_ts);
`

const upsert = `
INSERT INTO messages
    (team_id, channel_id, channel_name, msg_ts, thread_ts, sender_id, sender_name, content, permalink, extracted_at)
VALUES
    (?, ?, ?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
ON CONFLICT(channel_id, msg_ts) DO UPDATE SET
    content      = excluded.content,
    thread_ts    = excluded.thread_ts,
    sender_id    = excluded.sender_id,
    sender_name  = excluded.sender_name,
    channel_name = excluded.channel_name,
    permalink    = excluded.permalink,
    extracted_at = excluded.extracted_at
`

type Message struct {
	MsgTs      string  `json:"msg_ts"`
	ThreadTs   *string `json:"thread_ts"`
	SenderID   *string `json:"sender_id"`
	SenderName *string `json:"sender_name"`
	Content    *string `json:"content"`
	Permalink  *string `json:"permalink"`
}

type BatchRequest struct {
	TeamID      string    `json:"team_id"`
	ChannelID   string    `json:"channel_id"`
	ChannelName *string   `json:"channel_name"`
	Messages    []Message `json:"messages"`
}

type ReadMessage struct {
	ID          int64   `json:"id"`
	TeamID      string  `json:"team_id"`
	ChannelID   string  `json:"channel_id"`
	ChannelName *string `json:"channel_name"`
	MsgTs       string  `json:"msg_ts"`
	ThreadTs    *string `json:"thread_ts"`
	SenderID    *string `json:"sender_id"`
	SenderName  *string `json:"sender_name"`
	Content     *string `json:"content"`
	Permalink   *string `json:"permalink"`
	ExtractedAt *string `json:"extracted_at"`
}

type ReadQuery struct {
	Channel string `json:"channel,omitempty"`
	Sender  string `json:"sender,omitempty"`
	Q       string `json:"q,omitempty"`
	FromTs  string `json:"from_ts,omitempty"`
	ToTs    string `json:"to_ts,omitempty"`
	Limit   int    `json:"limit"`
}

func main() {
	var (
		dataDir = flag.String("data-dir", ".", "Directory to store slack.db")
		port    = flag.String("port", "9901", "Server port")
		host    = flag.String("host", "127.0.0.1", "Server host")
	)
	flag.Parse()

	dbPath := filepath.Join(*dataDir, "slack.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	for _, stmt := range strings.Split(schema, ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := db.Exec(stmt); err != nil {
			log.Fatal(err)
		}
	}
	if n, err := backfillThreadTsFromPermalinks(db); err != nil {
		log.Printf("thread_ts backfill error: %v", err)
	} else if n > 0 {
		log.Printf("Backfilled thread_ts for %d messages", n)
	}

	http.HandleFunc("/", handleAPIDocs)

	http.HandleFunc("/api/slack", func(w http.ResponseWriter, r *http.Request) {
		if handleCORS(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var req BatchRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if req.TeamID == "" || req.ChannelID == "" || len(req.Messages) == 0 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		upserted := 0
		for _, m := range req.Messages {
			if m.MsgTs == "" {
				continue
			}
			normalizeMessageThreadTs(&m)
			res, err := db.Exec(upsert,
				req.TeamID, req.ChannelID, req.ChannelName,
				m.MsgTs, m.ThreadTs, m.SenderID, m.SenderName, m.Content, m.Permalink,
			)
			if err != nil {
				log.Printf("upsert error: %v", err)
				continue
			}
			if n, _ := res.RowsAffected(); n > 0 {
				upserted++
			}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]int{"upserted": upserted})
	})

	http.HandleFunc("/api/read", func(w http.ResponseWriter, r *http.Request) {
		if handleCORS(w, r) {
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		query, err := readQueryFromRequest(r, false)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		messages, err := queryMessages(db, query)
		if err != nil {
			log.Printf("read query error: %v", err)
			http.Error(w, "query failed", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"count":    len(messages),
			"filters":  query,
			"messages": messages,
		})
	})

	http.HandleFunc("/api/read/md", func(w http.ResponseWriter, r *http.Request) {
		if handleCORS(w, r) {
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		query, err := readQueryFromRequest(r, true)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		messages, err := queryMessages(db, query)
		if err != nil {
			log.Printf("read md query error: %v", err)
			http.Error(w, "query failed", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write([]byte(renderMarkdown(messages, query)))
	})

	http.HandleFunc("/api/read/html", func(w http.ResponseWriter, r *http.Request) {
		if handleCORS(w, r) {
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		query, err := readQueryFromRequest(r, true)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		messages, err := queryMessages(db, query)
		if err != nil {
			log.Printf("read html query error: %v", err)
			http.Error(w, "query failed", http.StatusInternalServerError)
			return
		}

		page, err := renderHTMLPage(messages, query)
		if err != nil {
			log.Printf("render html error: %v", err)
			http.Error(w, "render failed", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(page))
	})

	http.HandleFunc("/api/thread/md", func(w http.ResponseWriter, r *http.Request) {
		if handleCORS(w, r) {
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		channelID, threadTs, err := threadQueryFromRequest(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		messages, err := queryThread(db, channelID, threadTs)
		if err != nil {
			log.Printf("thread query error: %v", err)
			http.Error(w, "query failed", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write([]byte(renderThreadMarkdown(messages, channelID, threadTs)))
	})

	addr := fmt.Sprintf("%s:%s", *host, *port)
	log.Printf("Listening on http://%s", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}

func handleCORS(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")

	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}

func handleAPIDocs(w http.ResponseWriter, r *http.Request) {
	if handleCORS(w, r) {
		return
	}
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(apiDocsHTML()))
}

func apiDocsHTML() string {
	return apiDocsTemplate
}

func normalizeMessageThreadTs(m *Message) {
	if m.ThreadTs != nil && *m.ThreadTs != "" {
		return
	}
	if m.Permalink == nil || *m.Permalink == "" {
		return
	}
	if threadTs := permalinkThreadTs(*m.Permalink); threadTs != "" {
		m.ThreadTs = &threadTs
	}
}

func backfillThreadTsFromPermalinks(db *sql.DB) (int, error) {
	rows, err := db.Query(`
SELECT id, permalink
FROM messages
WHERE (thread_ts IS NULL OR thread_ts = '')
  AND permalink LIKE '%thread_ts=%'`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	type update struct {
		id       int64
		threadTs string
	}
	updates := []update{}
	for rows.Next() {
		var id int64
		var permalink string
		if err := rows.Scan(&id, &permalink); err != nil {
			return 0, err
		}
		if threadTs := permalinkThreadTs(permalink); threadTs != "" {
			updates = append(updates, update{id: id, threadTs: threadTs})
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(updates) == 0 {
		return 0, nil
	}

	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`UPDATE messages SET thread_ts = ? WHERE id = ? AND (thread_ts IS NULL OR thread_ts = '')`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	changed := 0
	for _, u := range updates {
		res, err := stmt.Exec(u.threadTs, u.id)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			changed += int(n)
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return changed, nil
}

func readQueryFromRequest(r *http.Request, defaultLastSevenDays bool) (ReadQuery, error) {
	values := r.URL.Query()
	query := ReadQuery{
		Channel: strings.TrimSpace(firstQuery(values, "channel", "channel_id", "channel_name")),
		Sender:  strings.TrimSpace(values.Get("sender")),
		Q:       strings.TrimSpace(firstQuery(values, "q", "search", "keyword")),
		Limit:   1000,
	}

	if limit := strings.TrimSpace(values.Get("limit")); limit != "" {
		n, err := strconv.Atoi(limit)
		if err != nil || n < 1 {
			return query, fmt.Errorf("invalid limit")
		}
		query.Limit = n
	}

	fromRaw := strings.TrimSpace(firstQuery(values, "from", "since", "start"))
	toRaw := strings.TrimSpace(firstQuery(values, "to", "until", "end"))
	// A keyword search spans all stored history unless a time range is given.
	if defaultLastSevenDays && fromRaw == "" && toRaw == "" && query.Q == "" {
		fromRaw = time.Now().AddDate(0, 0, -7).Format(time.RFC3339)
	}

	var err error
	if fromRaw != "" {
		query.FromTs, err = parseTimeFilter(fromRaw, false)
		if err != nil {
			return query, fmt.Errorf("invalid from/since/start: %w", err)
		}
	}
	if toRaw != "" {
		query.ToTs, err = parseTimeFilter(toRaw, true)
		if err != nil {
			return query, fmt.Errorf("invalid to/until/end: %w", err)
		}
	}

	return query, nil
}

func firstQuery(values url.Values, names ...string) string {
	for _, name := range names {
		if got := values.Get(name); got != "" {
			return got
		}
	}
	return ""
}

func parseTimeFilter(raw string, endOfDay bool) (string, error) {
	if strings.Contains(raw, ".") {
		if _, err := strconv.ParseFloat(raw, 64); err != nil {
			return "", err
		}
		return raw, nil
	}
	if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
		if n > 9999999999 {
			n = n / 1000
		}
		return fmt.Sprintf("%d.000000", n), nil
	}

	layouts := []string{
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
		"2006-01-02",
	}
	for _, layout := range layouts {
		t, err := time.ParseInLocation(layout, raw, time.Local)
		if err != nil {
			continue
		}
		if endOfDay && layout == "2006-01-02" {
			t = t.AddDate(0, 0, 1).Add(-time.Microsecond)
		}
		return fmt.Sprintf("%d.%06d", t.Unix(), t.Nanosecond()/1000), nil
	}
	return "", fmt.Errorf("expected Slack ts, Unix time, RFC3339, or YYYY-MM-DD")
}

func queryMessages(db *sql.DB, query ReadQuery) ([]ReadMessage, error) {
	where := []string{"1=1"}
	args := []any{}
	if query.Channel != "" {
		where = append(where, "(channel_id = ? OR channel_name = ?)")
		args = append(args, query.Channel, query.Channel)
	}
	if query.Sender != "" {
		where = append(where, "(sender_name LIKE ? OR sender_id LIKE ?)")
		prefix := query.Sender + "%"
		args = append(args, prefix, prefix)
	}
	for _, term := range searchTerms(query.Q) {
		where = append(where, `content LIKE ? ESCAPE '\'`)
		args = append(args, "%"+escapeLike(term)+"%")
	}
	if query.FromTs != "" {
		where = append(where, "CAST(msg_ts AS REAL) >= CAST(? AS REAL)")
		args = append(args, query.FromTs)
	}
	if query.ToTs != "" {
		where = append(where, "CAST(msg_ts AS REAL) <= CAST(? AS REAL)")
		args = append(args, query.ToTs)
	}

	stmt := `
SELECT id, team_id, channel_id, channel_name, msg_ts, thread_ts, sender_id, sender_name, content, permalink, extracted_at
FROM messages
WHERE ` + strings.Join(where, " AND ") + `
ORDER BY date(CAST(msg_ts AS REAL), 'unixepoch', 'localtime') DESC, channel_name, channel_id, COALESCE(NULLIF(thread_ts, ''), msg_ts), CAST(msg_ts AS REAL)
LIMIT ?`
	args = append(args, query.Limit)

	rows, err := db.Query(stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	messages := []ReadMessage{}
	for rows.Next() {
		var m ReadMessage
		if err := rows.Scan(&m.ID, &m.TeamID, &m.ChannelID, &m.ChannelName, &m.MsgTs, &m.ThreadTs, &m.SenderID, &m.SenderName, &m.Content, &m.Permalink, &m.ExtractedAt); err != nil {
			return nil, err
		}
		messages = append(messages, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	inferMissingThreadTs(messages)
	sortReadMessages(messages)
	return messages, nil
}

// searchTerms splits a search string on whitespace; double-quoted segments
// are kept together as one phrase. All terms must match (AND).
func searchTerms(q string) []string {
	var terms []string
	var cur strings.Builder
	inQuote := false
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			terms = append(terms, s)
		}
		cur.Reset()
	}
	for _, r := range q {
		switch {
		case r == '"':
			inQuote = !inQuote
			if !inQuote {
				flush()
			}
		case !inQuote && (r == ' ' || r == '\t' || r == '\n'):
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return terms
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func inferMissingThreadTs(messages []ReadMessage) {
	indexes := make([]int, len(messages))
	for i := range messages {
		indexes[i] = i
	}
	sort.SliceStable(indexes, func(i, j int) bool {
		left := messages[indexes[i]]
		right := messages[indexes[j]]
		leftDay := formatSlackDay(left.MsgTs)
		rightDay := formatSlackDay(right.MsgTs)
		if leftDay != rightDay {
			return leftDay < rightDay
		}
		leftChannel := channelLabel(left)
		rightChannel := channelLabel(right)
		if leftChannel != rightChannel {
			return leftChannel < rightChannel
		}
		return slackTsLess(left.MsgTs, right.MsgTs)
	})

	for pos, messageIndex := range indexes {
		if pos == 0 || pos == len(indexes)-1 {
			continue
		}
		prev := messages[indexes[pos-1]]
		next := messages[indexes[pos+1]]
		current := messages[messageIndex]

		if hasExplicitThreadTs(current) || !isEmptyMessage(current) {
			continue
		}
		prevThread := explicitThreadTs(prev)
		nextThread := explicitThreadTs(next)
		if prevThread == "" || prevThread != nextThread {
			continue
		}
		if formatSlackDay(prev.MsgTs) != formatSlackDay(current.MsgTs) || formatSlackDay(next.MsgTs) != formatSlackDay(current.MsgTs) {
			continue
		}
		if channelLabel(prev) != channelLabel(current) || channelLabel(next) != channelLabel(current) {
			continue
		}

		threadTs := prevThread
		messages[messageIndex].ThreadTs = &threadTs
	}
}

func sortReadMessages(messages []ReadMessage) {
	sort.SliceStable(messages, func(i, j int) bool {
		left := messages[i]
		right := messages[j]

		leftDay := formatSlackDay(left.MsgTs)
		rightDay := formatSlackDay(right.MsgTs)
		if leftDay != rightDay {
			return leftDay > rightDay
		}

		leftChannel := channelLabel(left)
		rightChannel := channelLabel(right)
		if leftChannel != rightChannel {
			return leftChannel < rightChannel
		}

		leftThread := effectiveThreadTs(left)
		rightThread := effectiveThreadTs(right)
		if leftThread != rightThread {
			return slackTsLess(rightThread, leftThread)
		}

		return slackTsLess(left.MsgTs, right.MsgTs)
	})
}

func renderMarkdown(messages []ReadMessage, query ReadQuery) string {
	var b strings.Builder
	b.WriteString("# Slack Messages\n\n")
	b.WriteString(fmt.Sprintf("- Count: %d\n", len(messages)))
	if query.Channel != "" {
		b.WriteString(fmt.Sprintf("- Channel: `%s`\n", query.Channel))
	}
	if query.Sender != "" {
		b.WriteString(fmt.Sprintf("- Sender prefix: `%s`\n", query.Sender))
	}
	if query.Q != "" {
		b.WriteString(fmt.Sprintf("- Search: `%s`\n", query.Q))
	}
	if query.FromTs != "" {
		b.WriteString(fmt.Sprintf("- From: %s\n", formatSlackTs(query.FromTs)))
	}
	if query.ToTs != "" {
		b.WriteString(fmt.Sprintf("- To: %s\n", formatSlackTs(query.ToTs)))
	}
	b.WriteString("\n")

	if len(messages) == 0 {
		b.WriteString("_No messages found._\n")
		return b.String()
	}

	currentDay := ""
	currentChannel := ""
	currentThread := ""
	for _, m := range messages {
		day := formatSlackDay(m.MsgTs)
		if day != currentDay {
			currentDay = day
			currentChannel = ""
			currentThread = ""
			b.WriteString(fmt.Sprintf("## %s\n\n", day))
		}

		channel := channelLabel(m)
		if channel != currentChannel {
			if currentChannel != "" {
				b.WriteString("\n\n")
			}
			currentChannel = channel
			currentThread = ""
			b.WriteString(fmt.Sprintf("### %s\n\n", markdownText(channel)))
		}

		thread := effectiveThreadTs(m)
		if thread != currentThread {
			if currentThread != "" {
				b.WriteString("\n\n")
			}
			currentThread = thread
			b.WriteString(fmt.Sprintf("#### Thread %s\n\n", formatSlackTs(thread)))
		}

		sender := "unknown"
		if m.SenderName != nil && *m.SenderName != "" {
			sender = *m.SenderName
		} else if m.SenderID != nil && *m.SenderID != "" {
			sender = *m.SenderID
		}

		itemPrefix := "- "
		indentPrefix := "  "
		if thread != m.MsgTs {
			itemPrefix = "  - "
			indentPrefix = "    "
		}
		b.WriteString(fmt.Sprintf("%s`%s` %s", itemPrefix, formatSlackTime(m.MsgTs), markdownText(sender)))
		content := ""
		if m.Content != nil {
			content = strings.TrimSpace(*m.Content)
		}
		if content == "" {
			b.WriteString(": _(empty)_\n")
		} else if strings.Contains(content, "\n") {
			b.WriteString(":\n")
			for _, line := range strings.Split(content, "\n") {
				b.WriteString(fmt.Sprintf("%s%s\n", indentPrefix, markdownText(line)))
			}
		} else {
			b.WriteString(fmt.Sprintf(": %s\n", markdownText(content)))
		}
	}

	return b.String()
}

func effectiveThreadTs(m ReadMessage) string {
	if threadTs := explicitThreadTs(m); threadTs != "" {
		return threadTs
	}
	return m.MsgTs
}

func hasExplicitThreadTs(m ReadMessage) bool {
	return explicitThreadTs(m) != ""
}

func explicitThreadTs(m ReadMessage) string {
	if m.ThreadTs != nil && *m.ThreadTs != "" {
		return *m.ThreadTs
	}
	if m.Permalink != nil && *m.Permalink != "" {
		return permalinkThreadTs(*m.Permalink)
	}
	return ""
}

func isEmptyMessage(m ReadMessage) bool {
	return m.Content == nil || strings.TrimSpace(*m.Content) == ""
}

func channelLabel(m ReadMessage) string {
	if m.ChannelName != nil && *m.ChannelName != "" {
		return "#" + *m.ChannelName
	}
	return m.ChannelID
}

func slackTsLess(left string, right string) bool {
	leftSeconds, leftMicros, leftOK := splitSlackTs(left)
	rightSeconds, rightMicros, rightOK := splitSlackTs(right)
	if leftOK && rightOK {
		if leftSeconds != rightSeconds {
			return leftSeconds < rightSeconds
		}
		return leftMicros < rightMicros
	}
	return left < right
}

func permalinkThreadTs(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Query().Get("thread_ts")
}

func formatSlackTs(ts string) string {
	seconds, micros, ok := splitSlackTs(ts)
	if !ok {
		return ts
	}
	t := time.Unix(seconds, micros*1000).In(time.Local)
	return t.Format("2006-01-02 15:04:05")
}

func formatSlackDay(ts string) string {
	seconds, micros, ok := splitSlackTs(ts)
	if !ok {
		return "unknown-date"
	}
	t := time.Unix(seconds, micros*1000).In(time.Local)
	return t.Format("2006-01-02")
}

func formatSlackTime(ts string) string {
	seconds, micros, ok := splitSlackTs(ts)
	if !ok {
		return ts
	}
	t := time.Unix(seconds, micros*1000).In(time.Local)
	return t.Format("15:04:05")
}

func splitSlackTs(ts string) (int64, int64, bool) {
	parts := strings.SplitN(ts, ".", 2)
	seconds, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, 0, false
	}
	var micros int64
	if len(parts) == 2 {
		fraction := parts[1]
		if len(fraction) > 6 {
			fraction = fraction[:6]
		}
		fraction = fraction + strings.Repeat("0", 6-len(fraction))
		micros, err = strconv.ParseInt(fraction, 10, 64)
		if err != nil {
			return 0, 0, false
		}
	}
	return seconds, micros, true
}

func markdownText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return strings.ReplaceAll(text, "|", "\\|")
}

type pageData struct {
	Title string
	Body  template.HTML
}

func threadQueryFromRequest(r *http.Request) (string, string, error) {
	values := r.URL.Query()

	if rawURL := strings.TrimSpace(values.Get("url")); rawURL != "" {
		return parseSlackThreadURL(rawURL)
	}

	channelID := strings.TrimSpace(firstQuery(values, "channel", "channel_id"))
	threadTs := strings.TrimSpace(values.Get("thread_ts"))
	if channelID == "" || threadTs == "" {
		return "", "", fmt.Errorf("require ?url= or ?channel=&thread_ts=")
	}
	threadTs = normalizeThreadTs(threadTs)
	return channelID, threadTs, nil
}

func parseSlackThreadURL(raw string) (string, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", fmt.Errorf("invalid URL: %w", err)
	}

	parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	if len(parts) < 3 || parts[0] != "archives" {
		return "", "", fmt.Errorf("expected Slack archive URL: https://<team>.slack.com/archives/<channel>/p<ts>")
	}

	channelID := parts[1]
	last := parts[2]
	if !strings.HasPrefix(last, "p") {
		return "", "", fmt.Errorf("expected message id prefix 'p', got %q", last)
	}

	rawTs := strings.TrimPrefix(last, "p")
	threadTs := normalizeThreadTs(rawTs)
	return channelID, threadTs, nil
}

func normalizeThreadTs(raw string) string {
	if strings.Contains(raw, ".") {
		return raw
	}
	if len(raw) > 10 {
		return raw[:10] + "." + raw[10:]
	}
	return raw
}

func queryThread(db *sql.DB, channelID, threadTs string) ([]ReadMessage, error) {
	stmt := `
SELECT id, team_id, channel_id, channel_name, msg_ts, thread_ts, sender_id, sender_name, content, permalink, extracted_at
FROM messages
WHERE channel_id = ? AND (msg_ts = ? OR thread_ts = ?)
ORDER BY CAST(msg_ts AS REAL)`

	rows, err := db.Query(stmt, channelID, threadTs, threadTs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	messages := []ReadMessage{}
	for rows.Next() {
		var m ReadMessage
		if err := rows.Scan(&m.ID, &m.TeamID, &m.ChannelID, &m.ChannelName, &m.MsgTs, &m.ThreadTs, &m.SenderID, &m.SenderName, &m.Content, &m.Permalink, &m.ExtractedAt); err != nil {
			return nil, err
		}
		messages = append(messages, m)
	}
	return messages, rows.Err()
}

func renderThreadMarkdown(messages []ReadMessage, channelID, threadTs string) string {
	var b strings.Builder

	channelLabel := channelID
	if len(messages) > 0 && messages[0].ChannelName != nil && *messages[0].ChannelName != "" {
		channelLabel = "#" + *messages[0].ChannelName
	}

	b.WriteString(fmt.Sprintf("# Thread in %s\n\n", channelLabel))
	b.WriteString(fmt.Sprintf("- Thread: `%s` (%s)\n", threadTs, formatSlackTs(threadTs)))
	b.WriteString(fmt.Sprintf("- Messages: %d\n", len(messages)))
	b.WriteString(fmt.Sprintf("- Channel ID: `%s`\n", channelID))
	b.WriteString("\n")

	if len(messages) == 0 {
		b.WriteString("_No messages found for this thread._\n")
		return b.String()
	}

	for _, m := range messages {
		sender := "unknown"
		if m.SenderName != nil && *m.SenderName != "" {
			sender = *m.SenderName
		} else if m.SenderID != nil && *m.SenderID != "" {
			sender = *m.SenderID
		}

		isRoot := m.ThreadTs == nil || *m.ThreadTs == "" || *m.ThreadTs == m.MsgTs

		prefix := "- "
		indent := "  "
		if !isRoot {
			prefix = "  - "
			indent = "    "
		}

		b.WriteString(fmt.Sprintf("%s`%s` **%s**", prefix, formatSlackTime(m.MsgTs), markdownText(sender)))

		content := ""
		if m.Content != nil {
			content = strings.TrimSpace(*m.Content)
		}
		if content == "" {
			b.WriteString(": _(empty)_\n")
		} else if strings.Contains(content, "\n") {
			b.WriteString(":\n")
			for _, line := range strings.Split(content, "\n") {
				b.WriteString(fmt.Sprintf("%s%s\n", indent, markdownText(line)))
			}
		} else {
			b.WriteString(fmt.Sprintf(": %s\n", markdownText(content)))
		}
	}

	return b.String()
}

func renderHTMLPage(messages []ReadMessage, query ReadQuery) (string, error) {
	md := renderMarkdown(messages, query)
	body := template.HTML(markdownToHTML(md))

	tmpl, err := template.New("page").Parse(pageTemplate)
	if err != nil {
		return "", fmt.Errorf("parse template: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, pageData{Title: "Slack Messages", Body: body}); err != nil {
		return "", fmt.Errorf("execute template: %w", err)
	}
	return buf.String(), nil
}

func markdownToHTML(md string) string {
	lines := strings.Split(md, "\n")
	var b strings.Builder

	inUL := false
	var itemLines []string

	flushItem := func() {
		if len(itemLines) == 0 {
			return
		}
		text := strings.Join(itemLines, "\n")
		b.WriteString("<li>")
		b.WriteString(inlineHTML(text))
		b.WriteString("</li>\n")
		itemLines = nil
	}

	flushList := func() {
		flushItem()
		if inUL {
			b.WriteString("</ul>\n")
			inUL = false
		}
	}

	for _, line := range lines {
		trimmed := strings.TrimRight(line, " \t\r")

		switch {
		case strings.HasPrefix(trimmed, "# "):
			flushList()
			b.WriteString("<h1>" + inlineHTML(trimmed[2:]) + "</h1>\n")
			continue
		case strings.HasPrefix(trimmed, "## "):
			flushList()
			b.WriteString("<h2>" + inlineHTML(trimmed[3:]) + "</h2>\n")
			continue
		case strings.HasPrefix(trimmed, "### "):
			flushList()
			b.WriteString("<h3>" + inlineHTML(trimmed[4:]) + "</h3>\n")
			continue
		case strings.HasPrefix(trimmed, "#### "):
			flushList()
			b.WriteString("<h4>" + inlineHTML(trimmed[5:]) + "</h4>\n")
			continue
		case strings.HasPrefix(trimmed, "##### "):
			flushList()
			b.WriteString("<h5>" + inlineHTML(trimmed[6:]) + "</h5>\n")
			continue
		case strings.HasPrefix(trimmed, "###### "):
			flushList()
			b.WriteString("<h6>" + inlineHTML(trimmed[7:]) + "</h6>\n")
			continue
		}

		if strings.TrimSpace(trimmed) == "" {
			flushList()
			continue
		}

		if strings.HasPrefix(trimmed, "- ") {
			if !inUL {
				b.WriteString("<ul>\n")
				inUL = true
			}
			flushItem()
			itemLines = append(itemLines, trimmed[2:])
			continue
		}

		if inUL && len(itemLines) > 0 && strings.HasPrefix(trimmed, "  ") {
			itemLines = append(itemLines, trimmed[2:])
			continue
		}

		flushList()
		b.WriteString("<p>" + inlineHTML(trimmed) + "</p>\n")
	}

	flushList()
	return b.String()
}

func inlineHTML(text string) string {
	parts := strings.Split(text, "`")
	var b strings.Builder
	for i, part := range parts {
		if i%2 == 0 {
			b.WriteString(html.EscapeString(part))
		} else {
			b.WriteString("<code>")
			b.WriteString(html.EscapeString(part))
			b.WriteString("</code>")
		}
	}
	return b.String()
}

//go:embed templates/page.html
var pageTemplate string

//go:embed templates/api-docs.html
var apiDocsTemplate string