// SPDX-License-Identifier: AGPL-3.0-only

package messages

import (
	"fmt"
	"testing"
	"time"
)

func TestSenderLabelCache_TTLAndBound(t *testing.T) {
	var c senderLabelCache
	now := time.Unix(1000, 0)

	c.set("pos", "Alice", now, true)
	c.set("neg", "+123", now, false)

	if got, ok := c.get("pos", now.Add(time.Minute)); !ok || got != "Alice" {
		t.Fatalf("expected positive cache hit, got %q %v", got, ok)
	}
	if _, ok := c.get("neg", now.Add(senderCacheFallbackTTL+time.Second)); ok {
		t.Fatal("expected fallback cache entry to expire after short TTL")
	}
	if got, ok := c.get("pos", now.Add(senderCachePositiveTTL+time.Second)); ok || got != "" {
		t.Fatalf("expected positive entry to expire, got %q %v", got, ok)
	}

	// Exceeding senderCacheMax must stay bounded.
	for i := 0; i < senderCacheMax+200; i++ {
		c.set(fmt.Sprintf("k-%d", i), "v", now, true)
	}
	c.mu.Lock()
	n := len(c.entries)
	c.mu.Unlock()
	if n > senderCacheMax {
		t.Fatalf("cache size %d exceeded max %d", n, senderCacheMax)
	}
}

func TestGetQuotePreviews_Batch(t *testing.T) {
	md := newTestDB(t)
	chat := "q@g.us"
	addTestMsg(t, md, Message{
		Id:           "orig-1",
		ChatId:       chat,
		ContactId:    "alice@s.whatsapp.net",
		ContactShort: "Alice",
		Timestamp:    100,
		Text:         "original text",
		MediaKind:    "image",
		MediaProto:   []byte{1, 2, 3},
	})
	addTestMsg(t, md, Message{
		Id:        "orig-2",
		ChatId:    chat,
		FromMe:    true,
		Timestamp: 101,
		Text:      "my message",
	})

	previews, err := md.GetQuotePreviews([]string{"orig-1", "orig-2", "missing"})
	if err != nil {
		t.Fatalf("GetQuotePreviews error: %v", err)
	}
	if len(previews) != 2 {
		t.Fatalf("expected 2 previews, got %d", len(previews))
	}
	if p := previews["orig-1"]; p.Text != "original text" || p.ContactID != "alice@s.whatsapp.net" {
		t.Errorf("unexpected orig-1 preview: %+v", p)
	}
	if p := previews["orig-2"]; !p.FromMe || p.Text != "my message" {
		t.Errorf("unexpected orig-2 preview: %+v", p)
	}
}

func TestLabelSenders_FallbackKeyDoesNotCollide(t *testing.T) {
	sm, _ := newTestSessionManager(t)
	lid := "555@lid"
	addTestMsg(t, sm.db, Message{
		Id:           "q-empty",
		ChatId:       "g@g.us",
		ContactId:    lid,
		ContactShort: "555", // bare number fallback
		Timestamp:    100,
		Text:         "original",
	})
	msgs := []Message{
		{Id: "m1", ChatId: "g@g.us", ContactId: lid, ContactShort: "Eve", Timestamp: 101, Text: "hi"},
		{Id: "m2", ChatId: "g@g.us", ContactId: "666@lid", ContactShort: "Bob", Timestamp: 102, Text: "reply", QuoteId: "q-empty"},
	}
	sm.labelSenders(msgs)
	if msgs[0].ContactShort != "~Eve" {
		t.Errorf("m1 ContactShort = %q, want ~Eve", msgs[0].ContactShort)
	}
	if msgs[1].QuoteName != "555" {
		t.Errorf("m2 QuoteName = %q, want 555 (must not inherit m1's fallback)", msgs[1].QuoteName)
	}
}
