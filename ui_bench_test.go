// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/PalWorks/whatscli/messages"
)

func BenchmarkDisplayNameASCII(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = displayName("Alice Johnson")
	}
}

func BenchmarkDisplayNameUnicode(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = displayName("Alice\u2003👍\U0001F3FD\u3000Smith")
	}
}

func BenchmarkDropSkinTonesPlain(b *testing.B) {
	s := "A normal chat message with no skin tone modifiers at all."
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = dropSkinTones(s)
	}
}

func BenchmarkFormatRelativeTimeAt(b *testing.B) {
	now := time.Unix(1700010000, 0)
	ts := now.Add(-15 * time.Minute).Unix()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = formatRelativeTimeAt(ts, now)
	}
}

func BenchmarkGetMessagesString(b *testing.B) {
	oldCtx := ctx
	ctx = &AppContext{}
	defer func() { ctx = oldCtx }()
	oldWidth := messageWrapWidth
	messageWrapWidth = 100
	defer func() { messageWrapWidth = oldWidth }()

	msgs := make([]messages.Message, 200)
	for i := range msgs {
		msgs[i] = messages.Message{
			Id:           fmt.Sprintf("id-%d", i),
			ChatId:       "bench@s.whatsapp.net",
			ContactId:    fmt.Sprintf("u-%d@s.whatsapp.net", i%5),
			ContactShort: fmt.Sprintf("User %d", i%5),
			Timestamp:    uint64(1700000000 + i*30),
			FromMe:       i%3 == 0,
			Text:         fmt.Sprintf("Hello world message #%d with a bit of realistic text length.", i),
		}
	}

	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = getMessagesString(msgs)
	}
}
