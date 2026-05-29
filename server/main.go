package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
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
	FromTs  string `json:"from_ts,omitempty"`
	ToTs    string `json:"to_ts,omitempty"`
	Limit   int    `json:"limit"`
}

func main() {
	db, err := sql.Open("sqlite", "slack.db")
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

	http.HandleFunc("/api/debug-dom", func(w http.ResponseWriter, r *http.Request) {
		if handleCORS(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		data, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		const out = "../slack-dom-debug-latest.json"
		if err := os.WriteFile(out, data, 0644); err != nil {
			log.Printf("debug dump error: %v", err)
			http.Error(w, "write failed", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"path": out})
	})

	log.Println("Listening on http://localhost:8080")
	log.Fatal(http.ListenAndServe("localhost:8080", nil))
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

func readQueryFromRequest(r *http.Request, defaultLastSevenDays bool) (ReadQuery, error) {
	values := r.URL.Query()
	query := ReadQuery{
		Channel: strings.TrimSpace(firstQuery(values, "channel", "channel_id", "channel_name")),
		Sender:  strings.TrimSpace(values.Get("sender")),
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
	if defaultLastSevenDays && fromRaw == "" && toRaw == "" {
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
ORDER BY date(CAST(msg_ts AS REAL), 'unixepoch', 'localtime'), channel_name, channel_id, COALESCE(NULLIF(thread_ts, ''), msg_ts), CAST(msg_ts AS REAL)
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
	return messages, rows.Err()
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

		channel := m.ChannelID
		if m.ChannelName != nil && *m.ChannelName != "" {
			channel = "#" + *m.ChannelName
		}
		if channel != currentChannel {
			currentChannel = channel
			currentThread = ""
			b.WriteString(fmt.Sprintf("### %s\n\n", markdownText(channel)))
		}

		thread := m.MsgTs
		if m.ThreadTs != nil && *m.ThreadTs != "" {
			thread = *m.ThreadTs
		}
		if thread != currentThread {
			currentThread = thread
			b.WriteString(fmt.Sprintf("#### Thread %s\n\n", formatSlackTs(thread)))
		}

		sender := "unknown"
		if m.SenderName != nil && *m.SenderName != "" {
			sender = *m.SenderName
		} else if m.SenderID != nil && *m.SenderID != "" {
			sender = *m.SenderID
		}

		b.WriteString(fmt.Sprintf("- `%s` %s", formatSlackTime(m.MsgTs), markdownText(sender)))
		content := ""
		if m.Content != nil {
			content = strings.TrimSpace(*m.Content)
		}
		if content == "" {
			b.WriteString(": _(empty)_\n")
		} else if strings.Contains(content, "\n") {
			b.WriteString(":\n")
			for _, line := range strings.Split(content, "\n") {
				b.WriteString(fmt.Sprintf("  > %s\n", markdownText(line)))
			}
		} else {
			b.WriteString(fmt.Sprintf(": %s\n", markdownText(content)))
		}
	}

	return b.String()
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
