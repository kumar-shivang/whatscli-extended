// SPDX-License-Identifier: AGPL-3.0-only

package messages

import (
	"sync/atomic"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waHistorySync"
)

func TestDrainHistorySync_ProcessesAllQueuedEvents(t *testing.T) {
	sm, _ := newTestSessionManager(t)
	var processed atomic.Int32
	sm.historyProcessFunc = func(_ *waHistorySync.HistorySync) {
		time.Sleep(5 * time.Millisecond)
		processed.Add(1)
	}

	const total = 5
	for i := 0; i < total; i++ {
		sm.enqueueHistorySync(&waHistorySync.HistorySync{})
	}
	sm.drainHistorySync()

	if got := processed.Load(); got != total {
		t.Fatalf("processed %d queued history sync events on drain, want %d", got, total)
	}

	// Events arriving after drain must be ignored cleanly.
	sm.enqueueHistorySync(&waHistorySync.HistorySync{})
	if got := processed.Load(); got != total {
		t.Fatalf("expected post-drain event ignored, got %d processed", got)
	}
}
