// SPDX-License-Identifier: AGPL-3.0-only

package messages

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

// newTestDB creates an in-memory MessageDatabase for testing.
func newTestDB(t *testing.T) *MessageDatabase {
	t.Helper()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("failed to open in-memory db: %v", err)
	}
	md := &MessageDatabase{}
	if err := md.InitWithDB(db); err != nil {
		t.Fatalf("InitWithDB failed: %v", err)
	}
	return md
}

// addTestMsg is a helper that calls AddMessage and fails the test on error.
func addTestMsg(t *testing.T, md *MessageDatabase, msg Message) {
	t.Helper()
	if _, err := md.AddMessage(msg); err != nil {
		t.Fatalf("AddMessage failed for %s: %v", msg.Id, err)
	}
}

func TestInit_CreatesTables(t *testing.T) {
	md := newTestDB(t)

	// Verify conversations table exists by querying it
	_, err := md.db.Exec("SELECT jid, name, last_msg_time, preview, unread, is_pinned, is_archived FROM conversations LIMIT 1")
	if err != nil {
		t.Errorf("conversations table not created: %v", err)
	}

	// Verify messages table exists
	_, err = md.db.Exec("SELECT id, chat_id, contact_id, contact_name, contact_short, timestamp, from_me, forwarded, text FROM messages LIMIT 1")
	if err != nil {
		t.Errorf("messages table not created: %v", err)
	}

	// Verify index exists
	row := md.db.QueryRow("SELECT name FROM sqlite_master WHERE type='index' AND name='idx_messages_chat_id'")
	var indexName string
	if err := row.Scan(&indexName); err != nil {
		t.Errorf("idx_messages_chat_id index not created: %v", err)
	}
}

func TestClose(t *testing.T) {
	md := newTestDB(t)

	if err := md.Close(); err != nil {
		t.Fatalf("Close() returned error: %v", err)
	}

	// After close, queries should fail
	_, err := md.db.Query("SELECT 1")
	if err == nil {
		t.Error("expected error after Close(), got nil")
	}
}

func TestClose_NilDB(t *testing.T) {
	md := &MessageDatabase{} // db is nil
	if err := md.Close(); err != nil {
		t.Fatalf("Close() on nil db should not error, got: %v", err)
	}
}

func TestAddMessage_AndGetMessages(t *testing.T) {
	md := newTestDB(t)

	chatID := "123@s.whatsapp.net"
	msgs := []Message{
		{Id: "m1", ChatId: chatID, ContactId: "c1", ContactName: "Alice", ContactShort: "A", Timestamp: 1000, FromMe: false, Text: "Hello"},
		{Id: "m2", ChatId: chatID, ContactId: "c1", ContactName: "Alice", ContactShort: "A", Timestamp: 2000, FromMe: false, Text: "World"},
		{Id: "m3", ChatId: chatID, ContactId: "me", ContactName: "Me", ContactShort: "M", Timestamp: 1500, FromMe: true, Text: "Hi there"},
	}

	for _, msg := range msgs {
		addTestMsg(t, md, msg)
	}

	result, err := md.GetMessages(chatID)
	if err != nil {
		t.Fatalf("GetMessages error: %v", err)
	}
	if len(result) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(result))
	}

	// Verify ordering: should be by timestamp ASC → m1(1000), m3(1500), m2(2000)
	expectedOrder := []string{"m1", "m3", "m2"}
	for i, expected := range expectedOrder {
		if result[i].Id != expected {
			t.Errorf("index %d: expected ID %s, got %s", i, expected, result[i].Id)
		}
	}

	// Verify message content roundtrip
	if result[0].Text != "Hello" || result[0].ContactName != "Alice" {
		t.Errorf("message content mismatch: got text=%q name=%q", result[0].Text, result[0].ContactName)
	}
}

func TestAddMessage_DuplicateIgnored(t *testing.T) {
	md := newTestDB(t)

	msg := Message{Id: "dup1", ChatId: "chat1", ContactId: "c1", Timestamp: 1000, Text: "original"}

	addTestMsg(t, md, msg)

	// Insert duplicate with different text: the first write wins for text.
	msg.Text = "duplicate"
	_, _ = md.AddMessage(msg) // no error expected for IGNORE

	result, err := md.GetMessages("chat1")
	if err != nil {
		t.Fatalf("GetMessages error: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 message after duplicate insert, got %d", len(result))
	}
	if result[0].Text != "original" {
		t.Errorf("expected original text, got %q", result[0].Text)
	}
}

func TestUpsertConversation_InsertAndUpdate(t *testing.T) {
	md := newTestDB(t)

	conv := Conversation{
		JID:         "123@s.whatsapp.net",
		Name:        "Alice",
		LastMsgTime: 1000,
		Preview:     "Hello",
		Unread:      2,
		IsPinned:    false,
		IsArchived:  false,
	}

	// Insert
	if err := md.UpsertConversation(conv); err != nil {
		t.Fatalf("insert failed: %v", err)
	}

	convs, err := md.GetConversations()
	if err != nil {
		t.Fatalf("GetConversations failed: %v", err)
	}
	if len(convs) != 1 {
		t.Fatalf("expected 1 conversation, got %d", len(convs))
	}
	if convs[0].Name != "Alice" || convs[0].Preview != "Hello" || convs[0].IsArchived != false {
		t.Errorf("insert mismatch: name=%q preview=%q archived=%v", convs[0].Name, convs[0].Preview, convs[0].IsArchived)
	}

	// Update — also toggle IsArchived to true
	conv.Name = "Alice Updated"
	conv.Preview = "Bye"
	conv.LastMsgTime = 2000
	conv.IsArchived = true
	if err := md.UpsertConversation(conv); err != nil {
		t.Fatalf("update failed: %v", err)
	}

	convs, err = md.GetConversations()
	if err != nil {
		t.Fatalf("GetConversations after update failed: %v", err)
	}
	if len(convs) != 1 {
		t.Fatalf("expected 1 conversation after upsert, got %d", len(convs))
	}
	if convs[0].Name != "Alice Updated" || convs[0].Preview != "Bye" || convs[0].LastMsgTime != 2000 || convs[0].IsArchived != true {
		t.Errorf("update mismatch: name=%q preview=%q time=%d archived=%v", convs[0].Name, convs[0].Preview, convs[0].LastMsgTime, convs[0].IsArchived)
	}
}

func TestGetConversations_Multiple(t *testing.T) {
	md := newTestDB(t)

	convos := []Conversation{
		{JID: "a@s.whatsapp.net", Name: "Alice", LastMsgTime: 100},
		{JID: "b@s.whatsapp.net", Name: "Bob", LastMsgTime: 200},
		{JID: "c@g.us", Name: "Group C", LastMsgTime: 300},
	}
	for _, c := range convos {
		if err := md.UpsertConversation(c); err != nil {
			t.Fatalf("UpsertConversation failed for %s: %v", c.JID, err)
		}
	}

	result, err := md.GetConversations()
	if err != nil {
		t.Fatalf("GetConversations failed: %v", err)
	}
	if len(result) != 3 {
		t.Fatalf("expected 3 conversations, got %d", len(result))
	}
}

func TestGetMessages_EmptyChat(t *testing.T) {
	md := newTestDB(t)

	result, err := md.GetMessages("nonexistent@s.whatsapp.net")
	if err != nil {
		t.Fatalf("GetMessages error: %v", err)
	}
	if len(result) != 0 {
		t.Errorf("expected 0 messages, got %d", len(result))
	}
}

func TestGetMessages_SpecialChars(t *testing.T) {
	md := newTestDB(t)

	chatID := "special@s.whatsapp.net"
	msg := Message{
		Id:          "special1",
		ChatId:      chatID,
		ContactId:   "c1",
		ContactName: "O'Brien",
		Timestamp:   1000,
		Text:        "Hello 🌍! \"Quotes\" & 'apostrophes' and\nnewlines",
	}

	addTestMsg(t, md, msg)

	result, err := md.GetMessages(chatID)
	if err != nil {
		t.Fatalf("GetMessages error: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 message, got %d", len(result))
	}
	if result[0].Text != msg.Text {
		t.Errorf("special chars text mismatch:\nexpected: %q\ngot:      %q", msg.Text, result[0].Text)
	}
	if result[0].ContactName != "O'Brien" {
		t.Errorf("contact name mismatch: expected O'Brien, got %q", result[0].ContactName)
	}
}

// --- Tests for SearchMessages ---

func TestSearchMessages_InChat(t *testing.T) {
	md := newTestDB(t)
	chat := "chat1@s.whatsapp.net"
	addTestMsg(t, md, Message{Id: "s1", ChatId: chat, ContactId: "c1", Timestamp: 1000, Text: "Hello world"})
	addTestMsg(t, md, Message{Id: "s2", ChatId: chat, ContactId: "c1", Timestamp: 2000, Text: "Goodbye world"})
	addTestMsg(t, md, Message{Id: "s3", ChatId: chat, ContactId: "c1", Timestamp: 3000, Text: "Hello again"})
	addTestMsg(t, md, Message{Id: "s4", ChatId: "other@s.whatsapp.net", ContactId: "c2", Timestamp: 4000, Text: "Hello from other chat"})

	results, err := md.SearchMessages(chat, "Hello", 50)
	if err != nil {
		t.Fatalf("SearchMessages error: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 results scoped to chat, got %d", len(results))
	}
	// Newest first
	if results[0].Id != "s3" || results[1].Id != "s1" {
		t.Errorf("unexpected order: [%s, %s]", results[0].Id, results[1].Id)
	}
}

func TestSearchMessages_AllChats(t *testing.T) {
	md := newTestDB(t)
	addTestMsg(t, md, Message{Id: "a1", ChatId: "c1@s.whatsapp.net", ContactId: "x", Timestamp: 1000, Text: "Project Alpha update"})
	addTestMsg(t, md, Message{Id: "a2", ChatId: "c2@s.whatsapp.net", ContactId: "y", Timestamp: 2000, Text: "Alpha version released"})
	addTestMsg(t, md, Message{Id: "a3", ChatId: "c3@g.us", ContactId: "z", Timestamp: 3000, Text: "No match here"})

	results, err := md.SearchMessages("", "Alpha", 50)
	if err != nil {
		t.Fatalf("SearchMessages error: %v", err)
	}
	if len(results) != 2 {
		t.Fatalf("expected 2 cross-chat results, got %d", len(results))
	}
}

func TestSearchMessages_NoResults(t *testing.T) {
	md := newTestDB(t)
	addTestMsg(t, md, Message{Id: "n1", ChatId: "c1@s.whatsapp.net", ContactId: "x", Timestamp: 1000, Text: "Nothing interesting"})

	results, err := md.SearchMessages("c1@s.whatsapp.net", "xyznonexistent", 50)
	if err != nil {
		t.Fatalf("SearchMessages error: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("expected 0 results, got %d", len(results))
	}
}

func TestSearchMessages_EmptyKeyword(t *testing.T) {
	md := newTestDB(t)
	addTestMsg(t, md, Message{Id: "e1", ChatId: "c1@s.whatsapp.net", ContactId: "x", Timestamp: 1000, Text: "Something"})

	results, err := md.SearchMessages("c1@s.whatsapp.net", "", 50)
	if err != nil {
		t.Fatalf("SearchMessages error: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("empty keyword should return 0 results, got %d", len(results))
	}
}

func TestSearchMessages_Limit(t *testing.T) {
	md := newTestDB(t)
	chat := "c@s.whatsapp.net"
	for i := 0; i < 10; i++ {
		addTestMsg(t, md, Message{Id: fmt.Sprintf("lim%d", i), ChatId: chat, ContactId: "x", Timestamp: uint64(1000 + i), Text: "match"})
	}

	results, err := md.SearchMessages(chat, "match", 3)
	if err != nil {
		t.Fatalf("SearchMessages error: %v", err)
	}
	if len(results) != 3 {
		t.Errorf("expected 3 results with limit=3, got %d", len(results))
	}
}

// --- Tests for GetMessagesPaginated ---

func TestGetMessagesPaginated_Basic(t *testing.T) {
	md := newTestDB(t)
	chat := "chat@s.whatsapp.net"
	for i := 1; i <= 5; i++ {
		addTestMsg(t, md, Message{Id: fmt.Sprintf("p%d", i), ChatId: chat, ContactId: "c1", Timestamp: uint64(i * 1000), Text: fmt.Sprintf("msg %d", i)})
	}

	// Get messages before timestamp 4000 (should get p1, p2, p3)
	results, err := md.GetMessagesPaginated(chat, 4000, 50)
	if err != nil {
		t.Fatalf("GetMessagesPaginated error: %v", err)
	}
	if len(results) != 3 {
		t.Fatalf("expected 3 messages before ts=4000, got %d", len(results))
	}
	// Newest first (DESC order)
	if results[0].Id != "p3" || results[1].Id != "p2" || results[2].Id != "p1" {
		t.Errorf("unexpected order: [%s, %s, %s]", results[0].Id, results[1].Id, results[2].Id)
	}
}

func TestGetMessagesPaginated_Limit(t *testing.T) {
	md := newTestDB(t)
	chat := "chat@s.whatsapp.net"
	for i := 1; i <= 10; i++ {
		addTestMsg(t, md, Message{Id: fmt.Sprintf("pl%d", i), ChatId: chat, ContactId: "c1", Timestamp: uint64(i * 100), Text: "msg"})
	}

	results, err := md.GetMessagesPaginated(chat, 800, 3)
	if err != nil {
		t.Fatalf("GetMessagesPaginated error: %v", err)
	}
	if len(results) != 3 {
		t.Errorf("expected 3 messages with limit=3, got %d", len(results))
	}
}

func TestGetMessagesPaginated_NoOlderMessages(t *testing.T) {
	md := newTestDB(t)
	chat := "chat@s.whatsapp.net"
	addTestMsg(t, md, Message{Id: "only1", ChatId: chat, ContactId: "c1", Timestamp: 5000, Text: "only message"})

	// Before this message's timestamp — nothing exists
	results, err := md.GetMessagesPaginated(chat, 5000, 50)
	if err != nil {
		t.Fatalf("GetMessagesPaginated error: %v", err)
	}
	if len(results) != 0 {
		t.Errorf("expected 0 older messages, got %d", len(results))
	}
}

// ----- Audit fix regression tests (T-1) -----

func TestEscapeLike(t *testing.T) {
	tests := []struct {
		input, want string
	}{
		{"hello", "hello"},
		{"100%", `100\%`},
		{"a_b", `a\_b`},
		{`c\d`, `c\\d`},
		{`%_\`, `\%\_\\`},
	}
	for _, tt := range tests {
		got := escapeLike(tt.input)
		if got != tt.want {
			t.Errorf("escapeLike(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestSearchMessages_LikeMetacharsEscaped(t *testing.T) {
	md := newTestDB(t)
	chat := "chat@s.whatsapp.net"

	// Insert a message with literal % and _ in the text
	addTestMsg(t, md, Message{Id: "m1", ChatId: chat, ContactId: "c1", Timestamp: 1000, Text: "100% works"})
	addTestMsg(t, md, Message{Id: "m2", ChatId: chat, ContactId: "c1", Timestamp: 2000, Text: "foo_bar"})
	addTestMsg(t, md, Message{Id: "m3", ChatId: chat, ContactId: "c1", Timestamp: 3000, Text: "nothing special"})

	// Searching for "%" should only match the message containing literal %
	results, err := md.SearchMessages(chat, "%", 50)
	if err != nil {
		t.Fatalf("SearchMessages error: %v", err)
	}
	if len(results) != 1 || results[0].Id != "m1" {
		t.Errorf("search for '%%': expected [m1], got %v", msgIDs(results))
	}

	// Searching for "_" should only match the message containing literal _
	results, err = md.SearchMessages(chat, "_", 50)
	if err != nil {
		t.Fatalf("SearchMessages error: %v", err)
	}
	if len(results) != 1 || results[0].Id != "m2" {
		t.Errorf("search for '_': expected [m2], got %v", msgIDs(results))
	}
}

func TestInit_CreatesCompositeIndex(t *testing.T) {
	md := newTestDB(t)
	row := md.db.QueryRow("SELECT name FROM sqlite_master WHERE type='index' AND name='idx_messages_chat_ts'")
	var name string
	if err := row.Scan(&name); err != nil {
		t.Errorf("composite index idx_messages_chat_ts not found: %v", err)
	}
}

// msgIDs is a test helper that extracts message IDs for readable error output.
func msgIDs(msgs []Message) []string {
	ids := make([]string, len(msgs))
	for i, m := range msgs {
		ids[i] = m.Id
	}
	return ids
}

func TestAddMessages_BatchAndMediaFill(t *testing.T) {
	md := newTestDB(t)
	chat := "batch@s.whatsapp.net"

	// Insert initial batch: m1 (no media), m2 (with media).
	results, errs, err := md.AddMessages([]Message{
		{Id: "m1", ChatId: chat, ContactId: "c1", Timestamp: 100, Text: "one"},
		{Id: "m2", ChatId: chat, ContactId: "c1", Timestamp: 101, Text: "two", MediaKind: "image", MediaProto: []byte{1, 2}},
	})
	if err != nil {
		t.Fatalf("AddMessages error: %v", err)
	}
	for i, e := range errs {
		if e != nil {
			t.Fatalf("batch item %d error: %v", i, e)
		}
	}
	if results[0] != StoreInserted || results[1] != StoreInserted {
		t.Fatalf("expected both StoreInserted, got %v", results)
	}

	// Second batch: m1 gains media, m2 is unchanged, m3 is new.
	results, errs, err = md.AddMessages([]Message{
		{Id: "m1", ChatId: chat, ContactId: "c1", Timestamp: 100, Text: "one", MediaKind: "image", MediaProto: []byte{9}},
		{Id: "m2", ChatId: chat, ContactId: "c1", Timestamp: 101, Text: "two"},
		{Id: "m3", ChatId: chat, ContactId: "c1", Timestamp: 102, Text: "three"},
	})
	if err != nil {
		t.Fatalf("second AddMessages error: %v", err)
	}
	for i, e := range errs {
		if e != nil {
			t.Fatalf("second batch item %d error: %v", i, e)
		}
	}
	if results[0] != StoreMediaFilled || results[1] != StoreUnchanged || results[2] != StoreInserted {
		t.Fatalf("unexpected results: got %v, want [StoreMediaFilled StoreUnchanged StoreInserted]", results)
	}
}

func TestRaiseMessageStatus_ConcurrentWALWrite(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "concurrent_meta.db")
	dsn := dbPath + "?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000"

	db1, err := sql.Open("sqlite3", dsn)
	if err != nil {
		t.Fatalf("open db1: %v", err)
	}
	defer db1.Close()

	md1 := &MessageDatabase{}
	if err := md1.InitWithDB(db1); err != nil {
		t.Fatalf("InitWithDB: %v", err)
	}

	db2, err := sql.Open("sqlite3", dsn)
	if err != nil {
		t.Fatalf("open db2: %v", err)
	}
	defer db2.Close()

	const n = 40
	ids := make([]string, n)
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("msg-%d", i)
		ids[i] = id
		addTestMsg(t, md1, Message{
			Id:        id,
			ChatId:    "c@s.whatsapp.net",
			FromMe:    true,
			Timestamp: uint64(1000 + i),
			Text:      "hi",
			Status:    StatusSent,
		})
	}

	// Race a concurrent writer on a separate connection against RaiseMessageStatus.
	// With a deferred transaction, SQLite returns SQLITE_BUSY_SNAPSHOT; BEGIN IMMEDIATE avoids it.
	var wg sync.WaitGroup
	errCh := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 30; i++ {
			if _, err := db2.Exec(`INSERT OR IGNORE INTO messages (id, chat_id, contact_id, contact_name, contact_short, timestamp, from_me, forwarded, text) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				fmt.Sprintf("other-%d", i), "other@s.whatsapp.net", "x", "x", "x", 2000+i, false, false, "concurrent"); err != nil {
				errCh <- fmt.Errorf("writer failed: %w", err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			if _, _, err := md1.RaiseMessageStatus(ids, StatusDelivered); err != nil {
				errCh <- fmt.Errorf("RaiseMessageStatus failed: %w", err)
				return
			}
		}
	}()
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Error(e)
	}
}

func TestApplyContactImportUpdates_PreservesNewerFields(t *testing.T) {
	md := newTestDB(t)

	// Existing chat has newer preview/timestamp/unread than what importContacts saw.
	if err := md.UpsertConversation(Conversation{
		JID:         "alice@s.whatsapp.net",
		Name:        "12345",
		LastMsgTime: 5000,
		Preview:     "newest message",
		Unread:      7,
		IsPinned:    true,
		IsArchived:  false,
	}); err != nil {
		t.Fatalf("seed conversation: %v", err)
	}

	err := md.ApplyContactImportUpdates(
		[]Conversation{{JID: "alice@s.whatsapp.net", Name: "Alice", LastMsgTime: 100, Preview: "stale", Unread: 0, IsPinned: false}},
		[]Conversation{
			{JID: "alice@s.whatsapp.net", Name: "Stale", LastMsgTime: 100, Preview: "stale", Unread: 0},
			{JID: "group1@g.us", Name: "Team", LastMsgTime: 0, Preview: "New chat", Unread: 0},
		},
	)
	if err != nil {
		t.Fatalf("ApplyContactImportUpdates error: %v", err)
	}

	convs, err := md.GetConversations()
	if err != nil {
		t.Fatalf("GetConversations error: %v", err)
	}
	byJID := make(map[string]Conversation, len(convs))
	for _, c := range convs {
		byJID[c.JID] = c
	}

	alice := byJID["alice@s.whatsapp.net"]
	if alice.Name != "Alice" {
		t.Errorf("expected Alice's name updated to 'Alice', got %q", alice.Name)
	}
	if alice.LastMsgTime != 5000 || alice.Preview != "newest message" || alice.Unread != 7 || !alice.IsPinned {
		t.Errorf("expected Alice's non-name fields preserved, got %+v", alice)
	}

	if _, ok := byJID["group1@g.us"]; !ok {
		t.Errorf("expected new group1@g.us inserted")
	}
}

func TestGetRecentIncomingIDsForLatestSender_GroupChat(t *testing.T) {
	md := newTestDB(t)
	chat := "busy-group@g.us"
	senderA := "alice@s.whatsapp.net"
	senderB := "bob@s.whatsapp.net"

	// 49 older messages from Alice.
	for i := 0; i < 49; i++ {
		addTestMsg(t, md, Message{
			Id:        fmt.Sprintf("a-%02d", i),
			ChatId:    chat,
			ContactId: senderA,
			FromMe:    false,
			Timestamp: uint64(1000 + i),
			Text:      "from alice",
		})
	}
	// 55 newer messages from Bob sitting between Alice's older messages and her newest.
	for i := 0; i < 55; i++ {
		addTestMsg(t, md, Message{
			Id:        fmt.Sprintf("b-%02d", i),
			ChatId:    chat,
			ContactId: senderB,
			FromMe:    false,
			Timestamp: uint64(2000 + i),
			Text:      "from bob",
		})
	}
	// 1 newest message from Alice.
	addTestMsg(t, md, Message{
		Id:        "a-newest",
		ChatId:    chat,
		ContactId: senderA,
		FromMe:    false,
		Timestamp: 3000,
		Text:      "latest from alice",
	})

	sender, ids, err := md.GetRecentIncomingIDsForLatestSender(chat, 50)
	if err != nil {
		t.Fatalf("GetRecentIncomingIDsForLatestSender error: %v", err)
	}
	if sender != senderA {
		t.Fatalf("expected latest sender %q, got %q", senderA, sender)
	}
	if len(ids) != 50 {
		t.Fatalf("expected 50 message IDs from latest sender, got %d (%v)", len(ids), ids)
	}
	if ids[0] != "a-newest" {
		t.Errorf("expected newest ID first (a-newest), got %q", ids[0])
	}
}

func TestInitWithDB_SetsUserVersionAndIsIdempotent(t *testing.T) {
	md := newTestDB(t)
	var ver int
	if err := md.db.QueryRow("PRAGMA user_version").Scan(&ver); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	if ver != schemaVersion {
		t.Fatalf("user_version = %d, want %d", ver, schemaVersion)
	}
	// Re-running InitWithDB should fast-return without error.
	if err := md.InitWithDB(md.db); err != nil {
		t.Fatalf("second InitWithDB failed: %v", err)
	}
}

func TestGetLatestMessages_OrderAndLimit(t *testing.T) {
	md := newTestDB(t)
	chat := "latest@s.whatsapp.net"
	for i := 0; i < 10; i++ {
		addTestMsg(t, md, Message{
			Id:         fmt.Sprintf("m-%d", i),
			ChatId:     chat,
			Timestamp:  uint64(1000 + i),
			Text:       fmt.Sprintf("msg %d", i),
			MediaKind:  "image",
			MediaProto: []byte{1, 2},
		})
	}
	got, err := md.GetLatestMessages(chat, 3)
	if err != nil {
		t.Fatalf("GetLatestMessages error: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d messages, want 3", len(got))
	}
	if got[0].Id != "m-7" || got[1].Id != "m-8" || got[2].Id != "m-9" {
		t.Errorf("unexpected order: %v", msgIDs(got))
	}
	if got[0].MediaProto != nil {
		t.Errorf("expected media_proto omitted from GetLatestMessages")
	}
}

func TestKeysetPagination_TieBreaksByID(t *testing.T) {
	md := newTestDB(t)
	chat := "keyset@s.whatsapp.net"
	// Three messages share timestamp 1000.
	for _, m := range []Message{
		{Id: "a", ChatId: chat, Timestamp: 1000, Text: "a"},
		{Id: "b", ChatId: chat, Timestamp: 1000, Text: "b"},
		{Id: "c", ChatId: chat, Timestamp: 1000, Text: "c"},
		{Id: "d", ChatId: chat, Timestamp: 1001, Text: "d"},
	} {
		addTestMsg(t, md, m)
	}

	before, err := md.GetMessagesBeforeKey(chat, 1000, "c", 10)
	if err != nil {
		t.Fatalf("GetMessagesBeforeKey: %v", err)
	}
	if len(before) != 2 || before[0].Id != "a" || before[1].Id != "b" {
		t.Fatalf("before (1000, c): got %v, want [a b]", msgIDs(before))
	}

	after, err := md.GetMessagesAfterKey(chat, 1000, "a", 10)
	if err != nil {
		t.Fatalf("GetMessagesAfterKey: %v", err)
	}
	if len(after) != 3 || after[0].Id != "b" || after[1].Id != "c" || after[2].Id != "d" {
		t.Fatalf("after (1000, a): got %v, want [b c d]", msgIDs(after))
	}
}
