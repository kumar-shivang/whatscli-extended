// SPDX-License-Identifier: AGPL-3.0-only

package messages

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"go.mau.fi/whatsmeow/types"
)

// newBenchDB creates a file-backed WAL SQLite database for realistic benchmarks.
func newBenchDB(b *testing.B) *MessageDatabase {
	b.Helper()
	dbPath := filepath.Join(b.TempDir(), "bench_meta.db")
	db, err := sql.Open("sqlite3", dbPath+"?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000")
	if err != nil {
		b.Fatalf("open bench db: %v", err)
	}
	md := &MessageDatabase{}
	if err := md.InitWithDB(db); err != nil {
		_ = db.Close()
		b.Fatalf("init bench db: %v", err)
	}
	b.Cleanup(func() { _ = md.Close() })
	return md
}

func seedBenchMessages(b *testing.B, md *MessageDatabase, chat string, count int, withQuotes bool) []Message {
	b.Helper()
	msgs := make([]Message, count)
	for i := 0; i < count; i++ {
		sender := fmt.Sprintf("user-%d@s.whatsapp.net", i%10)
		m := Message{
			Id:           fmt.Sprintf("m-%s-%d", chat, i),
			ChatId:       chat,
			ContactId:    sender,
			ContactName:  fmt.Sprintf("User %d", i%10),
			ContactShort: fmt.Sprintf("User %d", i%10),
			Timestamp:    uint64(1700000000 + i),
			FromMe:       i%4 == 0,
			Text:         fmt.Sprintf("benchmark message number %d with keyword alpha", i),
			MediaKind:    "image",
			MediaProto:   make([]byte, 256),
		}
		if withQuotes && i > 0 && i%3 == 0 {
			m.QuoteId = fmt.Sprintf("m-%s-%d", chat, i-1)
			m.QuoteSender = fmt.Sprintf("user-%d@s.whatsapp.net", (i-1)%10)
			m.QuoteText = "quoted fallback text"
		}
		msgs[i] = m
	}
	if _, _, err := md.AddMessages(msgs); err != nil {
		b.Fatalf("seed bench messages: %v", err)
	}
	return msgs
}

func BenchmarkAddMessages(b *testing.B) {
	md := newBenchDB(b)
	const batchSize = 250
	b.ReportAllocs()
	for iter := 0; iter < b.N; iter++ {
		batch := make([]Message, batchSize)
		base := iter * batchSize
		for i := 0; i < batchSize; i++ {
			id := base + i
			batch[i] = Message{
				Id:           fmt.Sprintf("b-%d", id),
				ChatId:       "bench@s.whatsapp.net",
				ContactId:    "u@s.whatsapp.net",
				ContactName:  "User",
				ContactShort: "User",
				Timestamp:    uint64(1700000000 + id),
				Text:         "batch message payload",
			}
		}
		if _, _, err := md.AddMessages(batch); err != nil {
			b.Fatalf("AddMessages: %v", err)
		}
	}
}

func BenchmarkGetMessagesSince(b *testing.B) {
	md := newBenchDB(b)
	chat := "bench-chat@s.whatsapp.net"
	seedBenchMessages(b, md, chat, 2000, false)
	since := uint64(1700000000 + 1800)

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		msgs, err := md.GetMessagesSince(chat, since)
		if err != nil {
			b.Fatalf("GetMessagesSince: %v", err)
		}
		if len(msgs) != 200 {
			b.Fatalf("got %d msgs, want 200", len(msgs))
		}
	}
}

func BenchmarkSearchMessages(b *testing.B) {
	md := newBenchDB(b)
	chat := "bench-search@s.whatsapp.net"
	seedBenchMessages(b, md, chat, 5000, false)

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := md.SearchMessages(chat, "alpha", 50); err != nil {
			b.Fatalf("SearchMessages: %v", err)
		}
	}
}

func BenchmarkSearchMessagesRareMatch(b *testing.B) {
	md := newBenchDB(b)
	chat := "bench-search-rare@s.whatsapp.net"
	seedBenchMessages(b, md, chat, 5000, false)

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := md.SearchMessages(chat, "number 4999 ", 50); err != nil {
			b.Fatalf("SearchMessages: %v", err)
		}
	}
}

func BenchmarkSearchMessagesNoMatch(b *testing.B) {
	md := newBenchDB(b)
	chat := "bench-search-none@s.whatsapp.net"
	seedBenchMessages(b, md, chat, 5000, false)

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := md.SearchMessages(chat, "zzz_no_such_keyword_zzz", 50); err != nil {
			b.Fatalf("SearchMessages: %v", err)
		}
	}
}

func BenchmarkGetRecentIncomingIDsForLatestSender(b *testing.B) {
	md := newBenchDB(b)
	chat := "bench-group@g.us"
	seedBenchMessages(b, md, chat, 2000, false)

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, _, err := md.GetRecentIncomingIDsForLatestSender(chat, 50); err != nil {
			b.Fatalf("GetRecentIncomingIDsForLatestSender: %v", err)
		}
	}
}

func BenchmarkRaiseMessageStatus(b *testing.B) {
	md := newBenchDB(b)
	chat := "bench-status@s.whatsapp.net"
	msgs := seedBenchMessages(b, md, chat, 100, false)
	ids := make([]string, len(msgs))
	for i, m := range msgs {
		ids[i] = m.Id
	}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		if _, err := md.db.Exec(`UPDATE messages SET status = ? WHERE chat_id = ?`, StatusSent, chat); err != nil {
			b.Fatalf("reset status: %v", err)
		}
		b.StartTimer()
		if _, _, err := md.RaiseMessageStatus(ids, StatusRead); err != nil {
			b.Fatalf("RaiseMessageStatus: %v", err)
		}
	}
}

func BenchmarkRaiseMessageStatusDuplicate(b *testing.B) {
	md := newBenchDB(b)
	chat := "bench-status-dup@s.whatsapp.net"
	msgs := seedBenchMessages(b, md, chat, 100, false)
	ids := make([]string, len(msgs))
	for i, m := range msgs {
		ids[i] = m.Id
	}
	if _, _, err := md.RaiseMessageStatus(ids, StatusRead); err != nil {
		b.Fatalf("seed RaiseMessageStatus: %v", err)
	}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, _, err := md.RaiseMessageStatus(ids, StatusRead); err != nil {
			b.Fatalf("RaiseMessageStatus: %v", err)
		}
	}
}

func BenchmarkLabelSendersWithQuotes(b *testing.B) {
	md := newBenchDB(b)
	chat := "bench-quotes@g.us"
	seedBenchMessages(b, md, chat, 200, true)

	sm := &SessionManager{
		db: md,
		contactNamesOverride: func(jid types.JID) (string, string) {
			return "Name " + jid.User, jid.User
		},
	}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		msgs, err := md.GetMessagesSince(chat, 0)
		if err != nil {
			b.Fatalf("GetMessagesSince: %v", err)
		}
		sm.labelSenders(msgs)
	}
}
