package main

import (
	"database/sql"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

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
	md := renderMarkdown([]ReadMessage{
		{ChannelID: "C1", ChannelName: &channel, MsgTs: "1700000010.000001", ThreadTs: &thread, SenderName: &sender, Content: &content},
	}, ReadQuery{Limit: 100})

	for _, want := range []string{"## 2023-11-15", "### #eng", "#### Thread", "Lei Zhang", "> hello"} {
		if !strings.Contains(md, want) {
			t.Fatalf("expected markdown to contain %q:\n%s", want, md)
		}
	}
	for _, unwanted := range []string{"**Lei Zhang**", "[link]("} {
		if strings.Contains(md, unwanted) {
			t.Fatalf("expected markdown not to contain %q:\n%s", unwanted, md)
		}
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

func insertTestMessage(t *testing.T, db *sql.DB, channelID, channelName, senderName, senderID, content, msgTs string, threadTs *string) {
	t.Helper()
	_, err := db.Exec(upsert, "T1", channelID, channelName, msgTs, threadTs, senderID, senderName, content, nil)
	if err != nil {
		t.Fatal(err)
	}
}
