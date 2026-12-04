package main

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestHandleAPIDocs(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	handleAPIDocs(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); !strings.Contains(got, "text/html") {
		t.Fatalf("expected markdown content type, got %q", got)
	}
	for _, want := range []string{"Slack Radar API", "GET", "/api/read/md", "/api/read/html", "/api/read", "/api/slack", "/api/thread/md"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("expected API docs to contain %q:\n%s", want, rec.Body.String())
		}
	}
}

func TestHandleAPIDocsNotFoundForOtherPaths(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/missing", nil)

	handleAPIDocs(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status 404, got %d", rec.Code)
	}
}

func TestQueryMessagesWithANDFilters(t *testing.T) {
	db := newTestDB(t)
	insertTestMessage(t, db, "C1", "eng", "Lei Zhang", "U1", "hello", "1700000000.000001", nil)
	thread := "1700000000.000001"
	insertTestMessage(t, db, "C1", "eng", "Lei Zhang", "U1", "reply", "1700000010.000001", &thread)
	insertTestMessage(t, db, "C2", "sales", "Lei Zhang", "U1", "other channel", "1700000020.000001", nil)
	insertTestMessage(t, db, "C1", "eng", "Alice", "U2", "other sender", "1700000030.000001", nil)

	got, err := queryMessages(db, ReadQuery{
		Channel: "eng",
		Sender:  "Lei",
		FromTs:  "1700000000.000000",
		ToTs:    "1700000015.000000",
		Limit:   100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(got))
	}
}

func TestSearchTerms(t *testing.T) {
	got := searchTerms(`kafka  "open role"  hiring`)
	want := []string{"kafka", "open role", "hiring"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if len(searchTerms("   ")) != 0 {
		t.Fatal("blank query should yield no terms")
	}
}

func TestQueryMessagesKeywordSearch(t *testing.T) {
	db := newTestDB(t)
	insertTestMessage(t, db, "C1", "eng", "A", "U1", "We are Hiring a Kafka engineer", "1700000000.000001", nil)
	insertTestMessage(t, db, "C1", "eng", "A", "U1", "hiring a designer", "1700000010.000001", nil)
	insertTestMessage(t, db, "C2", "ops", "B", "U2", "100% uptime goal", "1700000020.000001", nil)
	insertTestMessage(t, db, "C2", "ops", "B", "U2", "1000 uptime goal", "1700000030.000001", nil)

	count := func(q ReadQuery) int {
		t.Helper()
		q.Limit = 100
		got, err := queryMessages(db, q)
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}

	if n := count(ReadQuery{Q: "hiring"}); n != 2 {
		t.Fatalf("case-insensitive match: expected 2, got %d", n)
	}
	if n := count(ReadQuery{Q: "hiring kafka"}); n != 1 {
		t.Fatalf("AND terms: expected 1, got %d", n)
	}
	if n := count(ReadQuery{Q: "hiring", Channel: "ops"}); n != 0 {
		t.Fatalf("search + channel filter: expected 0, got %d", n)
	}
	if n := count(ReadQuery{Q: "100%"}); n != 1 {
		t.Fatalf("LIKE wildcard must be escaped: expected 1, got %d", n)
	}
}

func TestSearchSkipsDefaultSevenDayWindow(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/read/md?q=kafka", nil)
	query, err := readQueryFromRequest(req, true)
	if err != nil {
		t.Fatal(err)
	}
	if query.Q != "kafka" || query.FromTs != "" {
		t.Fatalf("expected search without default window, got %+v", query)
	}
}

func TestQueryMessagesOrdersNewestDayFirst(t *testing.T) {
	db := newTestDB(t)
	insertTestMessage(t, db, "C1", "eng", "Lei Zhang", "U1", "old", "1700000000.000001", nil)
	insertTestMessage(t, db, "C1", "eng", "Lei Zhang", "U1", "new", "1700086400.000001", nil)

	got, err := queryMessages(db, ReadQuery{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(got))
	}
	if got[0].MsgTs != "1700086400.000001" {
		t.Fatalf("expected newest day first, got %s", got[0].MsgTs)
	}
}

func TestNormalizeMessageThreadTsFromPermalink(t *testing.T) {
	permalink := "https://example.slack.com/archives/C1/p1700000020000001?thread_ts=1700000000.000001&cid=C1"
	msg := Message{MsgTs: "1700000020.000001", Permalink: &permalink}

	normalizeMessageThreadTs(&msg)

	if msg.ThreadTs == nil || *msg.ThreadTs != "1700000000.000001" {
		t.Fatalf("expected thread_ts from permalink, got %#v", msg.ThreadTs)
	}
}

func TestUpsertUpdatesThreadTsOnConflict(t *testing.T) {
	db := newTestDB(t)
	insertTestMessage(t, db, "C1", "eng", "Lei Zhang", "U1", "reply", "1700000020.000001", nil)

	thread := "1700000000.000001"
	insertTestMessage(t, db, "C1", "eng", "Lei Zhang", "U1", "reply", "1700000020.000001", &thread)

	var got string
	if err := db.QueryRow(`SELECT thread_ts FROM messages WHERE channel_id = ? AND msg_ts = ?`, "C1", "1700000020.000001").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != thread {
		t.Fatalf("expected updated thread_ts %s, got %s", thread, got)
	}
}

func TestBackfillThreadTsFromPermalinks(t *testing.T) {
	db := newTestDB(t)
	permalink := "https://example.slack.com/archives/C1/p1700000020000001?thread_ts=1700000000.000001&cid=C1"
	if _, err := db.Exec(upsert, "T1", "C1", "eng", "1700000020.000001", nil, "U1", "Lei Zhang", "reply", permalink); err != nil {
		t.Fatal(err)
	}

	changed, err := backfillThreadTsFromPermalinks(db)
	if err != nil {
		t.Fatal(err)
	}
	if changed != 1 {
		t.Fatalf("expected 1 backfilled message, got %d", changed)
	}

	var got string
	if err := db.QueryRow(`SELECT thread_ts FROM messages WHERE channel_id = ? AND msg_ts = ?`, "C1", "1700000020.000001").Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "1700000000.000001" {
		t.Fatalf("expected backfilled thread_ts, got %s", got)
	}
}

func TestQueryMessagesInfersEmptyMessageThreadTsFromTimeline(t *testing.T) {
	db := newTestDB(t)
	thread := "1700000000.000001"
	insertTestMessage(t, db, "C1", "eng", "Lei Zhang", "U1", "root", thread, nil)
	insertTestMessage(t, db, "C1", "eng", "Lei Zhang", "U1", "before empty", "1700000010.000001", &thread)
	insertTestMessage(t, db, "C1", "eng", "Shihe Zhang", "U2", "", "1700000015.000001", nil)
	insertTestMessage(t, db, "C1", "eng", "Lei Zhang", "U1", "after empty", "1700000020.000001", &thread)

	got, err := queryMessages(db, ReadQuery{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range got {
		if m.MsgTs != "1700000015.000001" {
			continue
		}
		if m.ThreadTs == nil || *m.ThreadTs != thread {
			t.Fatalf("expected inferred thread_ts %s, got %#v", thread, m.ThreadTs)
		}
		return
	}
	t.Fatal("expected empty message in result")
}

func TestReadMDDefaultsToLastSevenDays(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/read/md", nil)
	query, err := readQueryFromRequest(req, true)
	if err != nil {
		t.Fatal(err)
	}
	if query.FromTs == "" {
		t.Fatal("expected default from timestamp")
	}

	seconds, _, ok := splitSlackTs(query.FromTs)
	if !ok {
		t.Fatalf("invalid Slack timestamp: %s", query.FromTs)
	}
	got := time.Unix(seconds, 0)
	want := time.Now().AddDate(0, 0, -7)
	if got.Before(want.Add(-time.Minute)) || got.After(want.Add(time.Minute)) {
		t.Fatalf("expected from timestamp near %s, got %s", want, got)
	}
}

func TestRenderMarkdownGroupsByChannelAndThread(t *testing.T) {
	channel := "eng"
	sender := "Lei Zhang"
	content := "hello\nreply context"
	thread := "1700000000.000001"
	replyContent := "reply from permalink thread"
	replyPermalink := "https://example.slack.com/archives/C1/p1700000020000001?thread_ts=1700000000.000001&cid=C1"
	md := renderMarkdown([]ReadMessage{
		{ChannelID: "C1", ChannelName: &channel, MsgTs: thread, SenderName: &sender, Content: &content},
		{ChannelID: "C1", ChannelName: &channel, MsgTs: "1700000020.000001", SenderName: &sender, Content: &replyContent, Permalink: &replyPermalink},
	}, ReadQuery{Limit: 100})

	for _, want := range []string{"## 2023-11-15", "### #eng", "#### Thread", "Lei Zhang", "reply context", "  - `06:13:40` Lei Zhang: reply from permalink thread"} {
		if !strings.Contains(md, want) {
			t.Fatalf("expected markdown to contain %q:\n%s", want, md)
		}
	}
	if got := strings.Count(md, "#### Thread"); got != 1 {
		t.Fatalf("expected one thread heading, got %d:\n%s", got, md)
	}
	for _, unwanted := range []string{"**Lei Zhang**", "[link]("} {
		if strings.Contains(md, unwanted) {
			t.Fatalf("expected markdown not to contain %q:\n%s", unwanted, md)
		}
	}
}

func TestRenderMarkdownSeparatesAdjacentThreads(t *testing.T) {
	channel := "eng"
	sender := "Lei Zhang"
	first := "first thread"
	second := "second thread"

	md := renderMarkdown([]ReadMessage{
		{ChannelID: "C1", ChannelName: &channel, MsgTs: "1700000000.000001", SenderName: &sender, Content: &first},
		{ChannelID: "C1", ChannelName: &channel, MsgTs: "1700000100.000001", SenderName: &sender, Content: &second},
	}, ReadQuery{Limit: 100})

	want := "- `06:13:20` Lei Zhang: first thread\n\n\n#### Thread 2023-11-15 06:15:00"
	if !strings.Contains(md, want) {
		t.Fatalf("expected adjacent threads to be separated by blank lines:\n%s", md)
	}
}

func TestRenderMarkdownSeparatesAdjacentChannels(t *testing.T) {
	eng := "eng"
	sales := "sales"
	sender := "Lei Zhang"
	first := "first channel"
	second := "second channel"

	md := renderMarkdown([]ReadMessage{
		{ChannelID: "C1", ChannelName: &eng, MsgTs: "1700000000.000001", SenderName: &sender, Content: &first},
		{ChannelID: "C2", ChannelName: &sales, MsgTs: "1700000100.000001", SenderName: &sender, Content: &second},
	}, ReadQuery{Limit: 100})

	want := "- `06:13:20` Lei Zhang: first channel\n\n\n### #sales"
	if !strings.Contains(md, want) {
		t.Fatalf("expected adjacent channels to be separated by blank lines:\n%s", md)
	}
}

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, stmt := range strings.Split(schema, ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestMarkdownToHTML(t *testing.T) {
	tests := []struct {
		name string
		md   string
		want []string
	}{
		{
			name: "headings",
			md:   "# Title\n\n## Subtitle\n",
			want: []string{"<h1>Title</h1>", "<h2>Subtitle</h2>"},
		},
		{
			name: "list items",
			md:   "- item 1\n- item 2\n",
			want: []string{"<ul>", "<li>item 1</li>", "<li>item 2</li>", "</ul>"},
		},
		{
			name: "inline code",
			md:   "some `code` here",
			want: []string{"<p>some <code>code</code> here</p>"},
		},
		{
			name: "multiline list item",
			md:   "- first\n  second\n",
			want: []string{"<li>first\nsecond</li>"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := markdownToHTML(tt.md)
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Fatalf("expected html to contain %q:\n%s", w, got)
				}
			}
		})
	}
}

func TestInlineHTML(t *testing.T) {
	tests := []struct {
		text string
		want string
	}{
		{"`code`", "<code>code</code>"},
		{"hello `world` test", "hello <code>world</code> test"},
		{"no code", "no code"},
		{"`a` & `b`", "<code>a</code> &amp; <code>b</code>"},
	}

	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			got := inlineHTML(tt.text)
			if got != tt.want {
				t.Fatalf("inlineHTML(%q) = %q, want %q", tt.text, got, tt.want)
			}
		})
	}
}

func TestRenderHTMLPage(t *testing.T) {
	channel := "eng"
	sender := "Lei Zhang"
	content := "hello"

	page, err := renderHTMLPage([]ReadMessage{
		{ChannelID: "C1", ChannelName: &channel, MsgTs: "1700000000.000001", SenderName: &sender, Content: &content},
	}, ReadQuery{Limit: 100})
	if err != nil {
		t.Fatalf("renderHTMLPage error: %v", err)
	}

	for _, want := range []string{"<!DOCTYPE html>", "<html", "<h1>", "<h2>", "<h3>", "<h4>", "<li>", "<script>", "<style>", "md-outline-sidebar"} {
		if !strings.Contains(page, want) {
			t.Fatalf("expected html page to contain %q", want)
		}
	}
}

func TestParseSlackThreadURL(t *testing.T) {
	tests := []struct {
		url            string
		wantChannel    string
		wantThreadTs   string
		wantErrContain string
	}{
		{
			url:          "https://compass-tech.slack.com/archives/CDA9DNYEP/p1780603701988869",
			wantChannel:  "CDA9DNYEP",
			wantThreadTs: "1780603701.988869",
		},
		{
			url:          "https://example.slack.com/archives/C12345/p1700000000000001",
			wantChannel:  "C12345",
			wantThreadTs: "1700000000.000001",
		},
		{
			url:            "https://example.slack.com/messages/C12345",
			wantErrContain: "expected Slack archive URL",
		},
		{
			url:            "not-a-url",
			wantErrContain: "expected Slack archive URL",
		},
	}

	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			ch, ts, err := parseSlackThreadURL(tt.url)
			if tt.wantErrContain != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil", tt.wantErrContain)
				}
				if !strings.Contains(err.Error(), tt.wantErrContain) {
					t.Fatalf("expected error containing %q, got %q", tt.wantErrContain, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ch != tt.wantChannel {
				t.Fatalf("channel = %q, want %q", ch, tt.wantChannel)
			}
			if ts != tt.wantThreadTs {
				t.Fatalf("thread_ts = %q, want %q", ts, tt.wantThreadTs)
			}
		})
	}
}

func TestNormalizeThreadTs(t *testing.T) {
	tests := []struct {
		raw  string
		want string
	}{
		{"1780603701988869", "1780603701.988869"},
		{"1700000000.000001", "1700000000.000001"},
		{"1234567890", "1234567890"},
		{"", ""},
	}
	for _, tt := range tests {
		got := normalizeThreadTs(tt.raw)
		if got != tt.want {
			t.Fatalf("normalizeThreadTs(%q) = %q, want %q", tt.raw, got, tt.want)
		}
	}
}

func TestQueryThread(t *testing.T) {
	db := newTestDB(t)
	rootTs := "1780603701.988869"
	insertTestMessage(t, db, "CDA9DNYEP", "general", "Alice", "U1", "hello team", rootTs, nil)
	insertTestMessage(t, db, "CDA9DNYEP", "general", "Bob", "U2", "hi alice", "1780603702.000001", &rootTs)
	insertTestMessage(t, db, "CDA9DNYEP", "general", "Charlie", "U3", "agree", "1780603703.000001", &rootTs)
	insertTestMessage(t, db, "CDA9DNYEP", "general", "Dave", "U4", "unrelated", "1780603704.000001", nil)

	got, err := queryThread(db, "CDA9DNYEP", rootTs)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 thread messages (root + 2 replies), got %d", len(got))
	}
	if got[0].MsgTs != rootTs {
		t.Fatalf("expected root first, got msg_ts=%s", got[0].MsgTs)
	}
	for _, m := range got {
		if m.MsgTs == "1780603704.000001" {
			t.Fatal("unrelated message should not be in thread results")
		}
	}
}

func TestRenderThreadMarkdown(t *testing.T) {
	channel := "general"
	rootTs := "1780603701.988869"
	content := "hello team"
	replyContent := "hi alice"
	emptyContent := ""

	md := renderThreadMarkdown([]ReadMessage{
		{ChannelID: "CDA9DNYEP", ChannelName: &channel, MsgTs: rootTs, SenderName: strPtr("Alice"), Content: &content},
		{ChannelID: "CDA9DNYEP", ChannelName: &channel, MsgTs: "1780603702.000001", SenderName: strPtr("Bob"), Content: &replyContent, ThreadTs: &rootTs},
		{ChannelID: "CDA9DNYEP", ChannelName: &channel, MsgTs: "1780603703.000001", SenderName: strPtr("Charlie"), Content: &emptyContent, ThreadTs: &rootTs},
	}, "CDA9DNYEP", rootTs)

	for _, want := range []string{
		"# Thread in #general",
		"Thread: `1780603701.988869`",
		"Messages: 3",
		"Alice",
		"hello team",
		"Bob",
		"hi alice",
		"Charlie",
		"_(empty)_",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("expected markdown to contain %q:\n%s", want, md)
		}
	}

	if got := strings.Count(md, "- `"); got != 3 {
		t.Fatalf("expected 3 message items (1 root + 2 replies), got %d:\n%s", got, md)
	}
	if got := strings.Count(md, "  - `"); got != 2 {
		t.Fatalf("expected 2 indented reply items, got %d:\n%s", got, md)
	}
}

func strPtr(s string) *string { return &s }

func insertTestMessage(t *testing.T, db *sql.DB, channelID, channelName, senderName, senderID, content, msgTs string, threadTs *string) {
	t.Helper()
	_, err := db.Exec(upsert, "T1", channelID, channelName, msgTs, threadTs, senderID, senderName, content, nil)
	if err != nil {
		t.Fatal(err)
	}
}
