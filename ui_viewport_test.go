// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"fmt"
	"testing"

	"github.com/PalWorks/whatscli/messages"
)

func TestTrimViewport_HysteresisAndCopies(t *testing.T) {
	msgs := make([]messages.Message, 10)
	for i := range msgs {
		msgs[i] = messages.Message{Id: fmt.Sprintf("m-%d", i)}
	}

	// At highWater (10), no trim occurs.
	kept, trimmed := trimViewport(msgs, 10, 6)
	if trimmed || len(kept) != 10 {
		t.Fatalf("expected no trim for len==highWater, got trimmed=%v len=%d", trimmed, len(kept))
	}

	// Past highWater (9), trims back to target (6) with a fresh backing array.
	kept, trimmed = trimViewport(msgs, 9, 6)
	if !trimmed || len(kept) != 6 {
		t.Fatalf("expected trim to 6, got trimmed=%v len=%d", trimmed, len(kept))
	}
	if kept[0].Id != "m-4" || kept[5].Id != "m-9" {
		t.Fatalf("unexpected kept slice: %s..%s", kept[0].Id, kept[5].Id)
	}
	if cap(kept) != 6 {
		t.Fatalf("expected fresh backing array of cap 6 so evicted messages can GC, got cap=%d", cap(kept))
	}
}
