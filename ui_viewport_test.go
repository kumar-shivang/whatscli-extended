// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"fmt"
	"testing"

	"github.com/PalWorks/whatscli/messages"
)

func TestTrimViewport_BoundsAndCopies(t *testing.T) {
	msgs := make([]messages.Message, 10)
	for i := range msgs {
		msgs[i] = messages.Message{Id: fmt.Sprintf("m-%d", i)}
	}

	kept, trimmed := trimViewport(msgs, 10)
	if trimmed || len(kept) != 10 {
		t.Fatalf("expected no trim for len==limit, got trimmed=%v len=%d", trimmed, len(kept))
	}

	kept, trimmed = trimViewport(msgs, 4)
	if !trimmed || len(kept) != 4 {
		t.Fatalf("expected trim to 4, got trimmed=%v len=%d", trimmed, len(kept))
	}
	if kept[0].Id != "m-6" || kept[3].Id != "m-9" {
		t.Fatalf("unexpected kept slice: %s..%s", kept[0].Id, kept[3].Id)
	}
	if cap(kept) != 4 {
		t.Fatalf("expected fresh backing array of cap 4 so evicted messages can GC, got cap=%d", cap(kept))
	}
}
