package main

import (
	"fmt"
	"sync"

	"github.com/PalWorks/whatscli/config"
	"github.com/PalWorks/whatscli/messages"
	"github.com/gdamore/tcell/v2"
)

// Terminal window title carrying the total unread count, e.g. "(3) whatscli".
// The desired title is set from RenderChatTable and applied to the live
// screen after the next draw, only when it changed.
var (
	titleMu      sync.Mutex
	windowTitle  string
	appliedTitle string
)

// unreadTitle returns the window title for a total unread count.
func unreadTitle(total int) string {
	if total > 0 {
		return fmt.Sprintf("(%d) whatscli", total)
	}
	return "whatscli"
}

// totalUnread sums unread messages over the chats, skipping muted ones
// (like the WhatsApp badge). isMuted may be nil.
func totalUnread(chats []*messages.Conversation, isMuted func(*messages.Conversation) bool) int {
	total := 0
	for _, c := range chats {
		if c == nil || c.Unread <= 0 {
			continue
		}
		if isMuted != nil && isMuted(c) {
			continue
		}
		total += int(c.Unread)
	}
	return total
}

// updateWindowTitle records the title for the current chat list.
func updateWindowTitle(chats []*messages.Conversation) {
	if !config.Config.General.UnreadInTitle {
		return
	}
	t := unreadTitle(totalUnread(chats, chatIsMuted))
	titleMu.Lock()
	windowTitle = t
	titleMu.Unlock()
}

// applyWindowTitle pushes a changed title to the terminal; call after draw.
func applyWindowTitle(screen tcell.Screen) {
	titleMu.Lock()
	defer titleMu.Unlock()
	if windowTitle != "" && windowTitle != appliedTitle {
		screen.SetTitle(windowTitle)
		appliedTitle = windowTitle
	}
}
