// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"fmt"
	"time"

	"github.com/PalWorks/whatscli/config"
	"github.com/PalWorks/whatscli/messages"
)

// Terminal window title carrying the total unread count, e.g. "(3) whatscli".
// The title is derived from ctx.AllChats after every draw and pushed to the
// terminal only when it changed. Everything here runs on the tview UI
// goroutine (the after-draw hook), so it needs no locking.

// titleRefreshInterval is how often the title is re-derived while idle, so a
// mute that expires (which fires no event) makes its unread messages count.
const titleRefreshInterval = 30 * time.Second

// titleSetter is the part of tcell.Screen the title needs.
type titleSetter interface{ SetTitle(string) }

// appliedTitle is the last title sent to the terminal.
var appliedTitle string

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

// applyTitle sends title to the screen unless it is already the applied one.
// It reports whether the terminal was touched.
func applyTitle(screen titleSetter, title string) bool {
	if title == appliedTitle {
		return false
	}
	screen.SetTitle(title)
	appliedTitle = title
	return true
}

// updateWindowTitle derives the title from the current chat list and applies
// it. Call it from the after-draw hook.
func updateWindowTitle(screen titleSetter) {
	if !config.Config.General.UnreadInTitle {
		return
	}
	applyTitle(screen, unreadTitle(totalUnread(ctx.AllChats, chatIsMuted)))
}

// startTitleRefresh re-derives the title every titleRefreshInterval so it
// follows mute expiry without forcing a full screen redraw. It stops with the app.
func startTitleRefresh() {
	if !config.Config.General.UnreadInTitle {
		return
	}
	go func() {
		t := time.NewTicker(titleRefreshInterval)
		defer t.Stop()
		for range t.C {
			ctx.App.QueueUpdate(func() {
				if ctx.Screen != nil {
					updateWindowTitle(ctx.Screen)
				}
			})
		}
	}()
}
