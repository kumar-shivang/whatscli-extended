// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/PalWorks/whatscli/messages"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

func TestChatListCoalescer_CoalescesBurst(t *testing.T) {
	var calls atomic.Int32
	var gotLen atomic.Int32
	done := make(chan struct{}, 4)
	c := &chatListCoalescer{
		window: 20 * time.Millisecond,
		flush: func(pq []*messages.Conversation, rev uint64) {
			calls.Add(1)
			gotLen.Store(int32(len(pq)))
			done <- struct{}{}
		},
	}

	c.schedule([]*messages.Conversation{{JID: "a@s.whatsapp.net"}})
	c.schedule([]*messages.Conversation{{JID: "a@s.whatsapp.net"}, {JID: "b@s.whatsapp.net"}})
	c.schedule([]*messages.Conversation{{JID: "a@s.whatsapp.net"}, {JID: "b@s.whatsapp.net"}, {JID: "c@s.whatsapp.net"}})

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for coalesced flush")
	}
	time.Sleep(40 * time.Millisecond)

	if calls.Load() != 1 {
		t.Errorf("expected 1 coalesced flush, got %d", calls.Load())
	}
	if gotLen.Load() != 3 {
		t.Errorf("expected latest snapshot of 3 chats, got %d", gotLen.Load())
	}
}

func TestChatListCoalescer_RejectsStaleRevision(t *testing.T) {
	c := &chatListCoalescer{}
	if !c.markApplied(2) {
		t.Fatal("expected rev 2 accepted")
	}
	if c.markApplied(1) {
		t.Fatal("expected stale rev 1 rejected")
	}
	if c.markApplied(2) {
		t.Fatal("expected duplicate rev 2 rejected")
	}
	if !c.markApplied(3) {
		t.Fatal("expected newer rev 3 accepted")
	}
}

func TestUpsertTableRow_ReusesCellsAndTrims(t *testing.T) {
	table := tview.NewTable()
	c1 := &messages.Conversation{JID: "a@s.whatsapp.net", Name: "Alice"}
	c2 := &messages.Conversation{JID: "b@s.whatsapp.net", Name: "Bob"}

	upsertTableRow(table, 0, "Alice", c1, 20, tcell.ColorWhite, "1m")
	upsertTableRow(table, 1, "Bob", c2, 20, tcell.ColorWhite, "2m")
	firstCell := table.GetCell(0, 0)
	firstTS := table.GetCell(0, 1)

	// Update row 0 in place — cell pointers must be reused.
	c1Updated := &messages.Conversation{JID: "a@s.whatsapp.net", Name: "Alice A"}
	upsertTableRow(table, 0, "Alice A", c1Updated, 24, tcell.ColorYellow, "just now")
	if table.GetCell(0, 0) != firstCell || table.GetCell(0, 1) != firstTS {
		t.Error("expected existing table cells to be reused")
	}
	if got := table.GetCell(0, 0).Text; got != "Alice A" {
		t.Errorf("name = %q, want Alice A", got)
	}
	if got := table.GetCell(0, 1).Text; got != "just now" {
		t.Errorf("time = %q, want just now", got)
	}

	trimTableRows(table, 1)
	if got := table.GetRowCount(); got != 1 {
		t.Errorf("row count = %d, want 1", got)
	}
}
