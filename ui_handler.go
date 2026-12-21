// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/PalWorks/whatscli/config"
	"github.com/PalWorks/whatscli/messages"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// chatListCoalesceWindow bounds how frequently bursts of chat list updates
// trigger a sort + RenderChatTable pass on the UI goroutine.
const chatListCoalesceWindow = 60 * time.Millisecond

type chatListCoalescer struct {
	mu         sync.Mutex
	window     time.Duration
	pending    []*messages.Conversation
	pendingSeq uint64
	seq        uint64
	appliedSeq uint64
	timer      *time.Timer
	flush      func([]*messages.Conversation, uint64)
}

func (c *chatListCoalescer) schedule(pq []*messages.Conversation) {
	c.mu.Lock()
	c.seq++
	c.pending = pq
	c.pendingSeq = c.seq
	if c.timer == nil {
		c.timer = time.AfterFunc(c.window, func() {
			c.mu.Lock()
			list := c.pending
			rev := c.pendingSeq
			c.pending = nil
			c.timer = nil
			c.mu.Unlock()
			if list != nil && c.flush != nil {
				c.flush(list, rev)
			}
		})
	}
	c.mu.Unlock()
}

// markApplied records rev if it is newer than the last applied revision and
// returns false for stale snapshots delivered out of order.
func (c *chatListCoalescer) markApplied(rev uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if rev <= c.appliedSeq {
		return false
	}
	c.appliedSeq = rev
	return true
}

var chatListUpdates = &chatListCoalescer{
	window: chatListCoalesceWindow,
}

func init() {
	chatListUpdates.flush = func(pq []*messages.Conversation, rev uint64) {
		ctx.App.QueueUpdateDraw(func() {
			if !chatListUpdates.markApplied(rev) {
				return
			}
			applyChatListUpdate(pq)
		})
	}
}

type UiHandler struct{}

// maxViewportMessages and viewportTrimBatch bound live incoming message
// accumulation with hysteresis: once NewMessage pushes ctx.CurRegions past
// maxViewportMessages, it trims back to maxViewportMessages-viewportTrimBatch
// so a full re-render happens once per viewportTrimBatch messages instead of on
// every single message. Explicit /more loads are never truncated by renderScreen.
const (
	maxViewportMessages = 600
	viewportTrimBatch   = 100
)

// trimViewport keeps at most the newest target messages in a freshly copied
// slice when len(msgs) exceeds highWater, so evicted messages can be GC'd.
func trimViewport(msgs []messages.Message, highWater, target int) ([]messages.Message, bool) {
	if highWater <= 0 || target <= 0 || target > highWater || len(msgs) <= highWater {
		return msgs, false
	}
	trimmed := make([]messages.Message, target)
	copy(trimmed, msgs[len(msgs)-target:])
	return trimmed, true
}

func (u UiHandler) NewMessage(msg messages.Message) {
	// QueueUpdateDraw must be called from a goroutine to avoid blocking the caller.
	go ctx.App.QueueUpdateDraw(func() {
		prev := lastShown(ctx.CurRegions)
		ctx.CurRegions = append(ctx.CurRegions, msg)
		var trimmed bool
		// Only trim live tail when the user hasn't explicitly expanded history
		// with /more (len > maxViewportMessages only from a burst of live msgs).
		if !expandedHistory {
			ctx.CurRegions, trimmed = trimViewport(ctx.CurRegions, maxViewportMessages, maxViewportMessages-viewportTrimBatch)
		}
		if strings.TrimSpace(msg.Text) == "" {
			return // not shown, as in a full redraw
		}
		if trimmed || (prev != nil && prev.FromMe && prev.Status != messages.StatusUnknown) {
			// Re-render when evicting older messages from the viewport or when
			// moving status ticks off the previous last message.
			renderScreen(ctx.CurRegions)
			return
		}
		PrintText(messageBlock(prev, &msg, messageWrapWidth, isGroupChat(), true))
	})
}

// lastShown is the last message of msgs that the pane shows, nil if none.
func lastShown(msgs []messages.Message) *messages.Message {
	for i := len(msgs) - 1; i >= 0; i-- {
		if strings.TrimSpace(msgs[i].Text) != "" {
			return &msgs[i]
		}
	}
	return nil
}

func (u UiHandler) NewScreen(msgs []messages.Message) {
	go ctx.App.QueueUpdateDraw(func() {
		renderScreen(msgs)
	})
}

// NewScreenWithStatus redraws the messages and prints errs and status after
// them in one queued draw, so the order is fixed (ROADMAP row 10).
func (u UiHandler) NewScreenWithStatus(msgs []messages.Message, status string, errs ...error) {
	go ctx.App.QueueUpdateDraw(func() {
		renderScreen(msgs)
		for _, err := range errs {
			PrintError(err)
		}
		if status != "" {
			PrintText(status)
		}
	})
}

// renderedChat is the chat the message pane last showed (UI goroutine only).
var renderedChat string

// expandedHistory records whether the user paged older messages into the open
// chat (e.g. via /more) so live NewMessage arrivals do not evict them.
var expandedHistory bool

// renderScreen replaces the message pane with msgs. UI goroutine only. A
// newly opened chat starts at its latest message; a redraw of the same chat
// keeps the user's scroll position and never discards older /more pages.
func renderScreen(msgs []messages.Message) {
	if w := paneWidth(); w > 0 {
		messageWrapWidth = w
	}
	switching := ctx.CurrentReceiver.Id != renderedChat
	if switching {
		expandedHistory = false
	} else if len(msgs) > len(ctx.CurRegions) && len(msgs) > maxViewportMessages {
		expandedHistory = true
	}
	ctx.TextView.Clear()
	screen := getMessagesString(msgs)
	ctx.TextView.SetText(screen)
	ctx.CurRegions = msgs
	if switching {
		renderedChat = ctx.CurrentReceiver.Id
		ctx.TextView.ScrollToEnd()
	}
	if screen == "" {
		if ctx.CurrentReceiver.Id == "" {
			PrintHelp()
		} else {
			PrintText("[::d] ~~~ no messages, press " + config.Config.Keymap.CommandBacklog + " to load backlog if available ~~~[::-]")
		}
	}
}

// UpdateChatList coalesces rapid chat list updates and renders the latest
// snapshot on the UI goroutine.
func (u UiHandler) UpdateChatList(pq []*messages.Conversation) {
	chatListUpdates.schedule(pq)
}

// applyChatListUpdate replaces ctx.AllChats, sorts it, and incrementally
// updates the chat tables. UI goroutine only.
func applyChatListUpdate(pq []*messages.Conversation) {
	// Update the store
	ctx.AllChats = make([]*messages.Conversation, len(pq))
	copy(ctx.AllChats, pq)

	// Sort the full list once
	sort.Slice(ctx.AllChats, func(i, j int) bool {
		a, b := ctx.AllChats[i], ctx.AllChats[j]

		// Pinned check
		if a.IsPinned && !b.IsPinned {
			return true
		}
		if !a.IsPinned && b.IsPinned {
			return false
		}

		// Time check (descending)
		return a.LastMsgTime > b.LastMsgTime
	})

	RenderChatTable()

	// Fill the mute cache off this goroutine, then redraw once.
	if ctx.SessionManager != nil {
		ids := make([]string, len(pq))
		for i, c := range pq {
			ids[i] = c.JID
		}
		ctx.SessionManager.WarmMuteCache(ids, func() {
			go ctx.App.QueueUpdateDraw(RenderChatTable)
		})
	}
}

// SetChats is a legacy no-op kept for UiMessageHandler interface compatibility.
func (u UiHandler) SetChats(ids []messages.Chat) {}

func (u UiHandler) PrintError(err error) {
	go ctx.App.QueueUpdateDraw(func() {
		PrintError(err)
	})
}

func (u UiHandler) PrintText(msg string) {
	go ctx.App.QueueUpdateDraw(func() {
		PrintText(msg)
	})
}

func (u UiHandler) PrintQR(qr string) {
	go ctx.App.QueueUpdateDraw(func() {
		fmt.Fprint(tview.ANSIWriter(ctx.TextView), qr+"\n")
	})
}

// PrintFile renders an image with show_command. The viewer runs in its own
// goroutine under a timeout; only writing its output is queued on the UI
// goroutine, so a slow viewer never freezes input or redraws (ROADMAP row 6).
func (u UiHandler) PrintFile(path string) {
	general := config.Config.General
	go func() {
		out, err := renderImage(general.ShowCommand, path, imageViewerTimeout,
			general.DownloadPath, general.PreviewPath)
		ctx.App.QueueUpdateDraw(func() {
			if err != nil {
				PrintError(err)
				return
			}
			_, _ = tview.ANSIWriter(ctx.TextView).Write(out)
		})
	}()
}

// OpenFile starts the system opener for path (a file or URL) without
// waiting for it. A start failure is returned; a failure reported by the
// opener when it exits is printed later.
func (u UiHandler) OpenFile(path string) error {
	return startOpener(openerCommand(path), u.PrintError)
}

func (u UiHandler) SetStatus(status messages.SessionStatus) {
	go ctx.App.QueueUpdateDraw(func() {
		UpdateStatusBar(status)
	})
}

// SetChatActivity shows what the other side of chat is doing in its title.
func (u UiHandler) SetChatActivity(chat, text string) {
	go ctx.App.QueueUpdateDraw(func() { setChatActivity(chat, text) })
}

// SetChatPresence shows a contact's online state in the chat title.
func (u UiHandler) SetChatPresence(chat, text string) {
	go ctx.App.QueueUpdateDraw(func() { setChatPresence(chat, text) })
}

// SetMessageStyle switches the message pane between "bubbles" and "classic"
// ("" toggles) for this session and redraws the open chat.
func (u UiHandler) SetMessageStyle(style string) {
	go ctx.App.QueueUpdateDraw(func() { applyMessageStyle(style) })
}

// SetVscodeMode switches the key bindings (the /vs-code-mode command).
func (u UiHandler) SetVscodeMode(mode string) {
	go ctx.App.QueueUpdateDraw(func() { applyVscodeMode(mode) })
}

// applyVscodeMode changes the key set, rebinds every key and refreshes the
// top bar hint. UI goroutine only.
func applyVscodeMode(mode string) {
	on := mode == "on" || (mode == "" && !config.Config.Ui.VscodeMode)
	if on {
		config.ApplyVscodeMode()
	} else {
		config.RevertVscodeMode()
	}
	LoadShortcuts()
	if ctx.HintBar != nil {
		ctx.HintBar.SetText(hintText(config.Config.Keymap, config.Config.General.CmdPrefix))
	}
	state := "off: standard keys"
	if on {
		state = "on: Alt keys"
	}
	PrintText("[::d]VS Code mode " + state + " (" + helpKeyFor(config.Config.Keymap) + " for help; set vscode_mode under [ui] to keep it)[::-]")
}

// OpenEmojiPicker opens the emoji picker (the /emoji command).
func (u UiHandler) OpenEmojiPicker() {
	go ctx.App.QueueUpdateDraw(func() { openEmojiPicker(true) })
}

// applyMessageStyle sets the message style and redraws the open chat. UI
// goroutine only.
func applyMessageStyle(style string) {
	if style == "" {
		style = "classic"
		if classicStyle() {
			style = "bubbles"
		}
	}
	config.Config.Ui.MessageStyle = style
	if ctx.CurrentReceiver.Id != "" {
		renderScreen(ctx.CurRegions)
	}
	PrintText("[::d]Message style: " + style + " (set message_style under [ui] in the config to keep it)[::-]")
}

func (u UiHandler) ShowColorList() {
	var b strings.Builder
	for idx := range tcell.ColorNames {
		b.WriteByte('[')
		b.WriteString(idx)
		b.WriteByte(']')
		b.WriteString(idx)
		b.WriteString("[-]\n")
	}
	PrintText(b.String())
}

func (u UiHandler) Clear() {
	go ctx.App.QueueUpdateDraw(func() {
		ctx.TextView.Clear()
		PrintHelp()
	})
}

// ReplaceText clears the pane (for example a QR code after login) and
// prints the help and txt in one queued draw, so the order is fixed.
func (u UiHandler) ReplaceText(txt string) {
	go ctx.App.QueueUpdateDraw(func() {
		ctx.TextView.Clear()
		PrintHelp()
		PrintText(txt)
	})
}

// PrintHelp opens the help window (the /help command).
func (u UiHandler) PrintHelp() {
	go ctx.App.QueueUpdateDraw(func() {
		showOverlay("help")
	})
}

func (u UiHandler) PrintCommands() {
	go ctx.App.QueueUpdateDraw(func() {
		PrintHelp()
	})
}

func (u UiHandler) Quit() {
	go ctx.App.QueueUpdateDraw(func() {
		ctx.App.Stop()
	})
}

// Beep rings the terminal bell through the app's screen, so the bell byte is
// written by tcell between frames instead of racing the UI's own output.
func (u UiHandler) Beep() {
	go ctx.App.QueueUpdate(func() {
		if ctx.Screen != nil {
			_ = ctx.Screen.Beep()
		}
	})
}

func (u UiHandler) UpdateQR(qr string, attempt int, timeout int) {
	// Pre-calculate the content to ensure atomic rendering
	// Translate ANSI codes in the QR string to tview tags to avoid using ANSIWriter during draw
	qtTrans := tview.TranslateANSI(qr)

	go ctx.App.QueueUpdateDraw(func() {
		// 1. Clear Screen
		ctx.TextView.Clear()

		// 2. Print Help
		PrintHelp()

		// 3. Construct Full Output (Header + QR)
		var output string
		if timeout > 0 {
			output = fmt.Sprintf("\n\n=== QR Code Generated (Attempt %d) - Auto-refreshing in %ds ===\n\nScan this with WhatsApp:\n\n", attempt, timeout)
		} else {
			output = fmt.Sprintf("\n\n=== QR Code Generated (Attempt %d) - Awaiting new QR code from WhatsApp Server ===\n\nScan this with WhatsApp:\n\n", attempt)
		}

		output += qtTrans + "\n"

		// 4. Atomic Write (Standard Writer)
		fmt.Fprint(ctx.TextView, output)

		// 5. Auto-scroll to QR code so it's visible without manual scrolling
		ctx.TextView.ScrollToEnd()

		// 6. Ensure input field is focused and cleared so commands can be entered
		ctx.App.SetFocus(ctx.TextInput)
	})
}
