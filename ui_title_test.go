// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"testing"

	"github.com/PalWorks/whatscli/messages"
)

type fakeScreen struct{ titles []string }

func (f *fakeScreen) SetTitle(t string) { f.titles = append(f.titles, t) }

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

// Walks the title through new messages, reading everything, mute, mute expiry
// and unmute, checking the terminal is only touched when the title changes.
func TestTitleTransitions(t *testing.T) {
	appliedTitle = ""
	a := &messages.Conversation{JID: "a", Unread: 2}
	b := &messages.Conversation{JID: "b", Unread: 5}
	chats := []*messages.Conversation{a, b}
	bMuted := false
	muted := func(c *messages.Conversation) bool { return c.JID == "b" && bMuted }
	scr := &fakeScreen{}
	refresh := func() bool { return applyTitle(scr, unreadTitle(totalUnread(chats, muted))) }

	steps := []struct {
		name    string
		change  func()
		want    string // title after the step
		touched bool
	}{
		{"first draw", func() {}, "(7) whatscli", true},
		{"unchanged redraw", func() {}, "(7) whatscli", false},
		{"new message", func() { a.Unread = 3 }, "(8) whatscli", true},
		{"mute b", func() { bMuted = true }, "(3) whatscli", true},
		{"mute expires", func() { bMuted = false }, "(8) whatscli", true},
		{"read all", func() { a.Unread, b.Unread = 0, 0 }, "whatscli", true},
		{"still zero", func() {}, "whatscli", false},
	}
	for _, s := range steps {
		s.change()
		if got := refresh(); got != s.touched {
			t.Errorf("%s: touched=%v, want %v", s.name, got, s.touched)
		}
		if appliedTitle != s.want {
			t.Errorf("%s: title %q, want %q", s.name, appliedTitle, s.want)
		}
	}
	if len(scr.titles) != 5 {
		t.Errorf("SetTitle called %d times, want 5: %v", len(scr.titles), scr.titles)
	}
}
