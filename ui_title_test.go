package main

import (
	"testing"

	"github.com/PalWorks/whatscli/messages"
)

func TestUnreadTitle(t *testing.T) {
	if got := unreadTitle(0); got != "whatscli" {
		t.Errorf("got %q", got)
	}
	if got := unreadTitle(3); got != "(3) whatscli" {
		t.Errorf("got %q", got)
	}
}

func TestTotalUnreadSkipsMuted(t *testing.T) {
	a := &messages.Conversation{JID: "a", Unread: 2}
	b := &messages.Conversation{JID: "b", Unread: 5}
	c := &messages.Conversation{JID: "c"}
	muted := func(x *messages.Conversation) bool { return x.JID == "b" }
	if got := totalUnread([]*messages.Conversation{a, b, c, nil}, muted); got != 2 {
		t.Errorf("got %d, want 2", got)
	}
	if got := totalUnread([]*messages.Conversation{a, b}, nil); got != 7 {
		t.Errorf("got %d, want 7", got)
	}
}
