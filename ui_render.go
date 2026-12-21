// SPDX-License-Identifier: AGPL-3.0-only

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode"

	"github.com/PalWorks/whatscli/config"
	"github.com/PalWorks/whatscli/messages"
	"github.com/gdamore/tcell/v2"
	"github.com/rivo/tview"
)

// get a string representation of all messages for chat, wrapped to the
// width of the message pane
func getMessagesString(msgs []messages.Message) string {
	var out strings.Builder
	var prev *messages.Message
	group := isGroupChat()
	last := lastShown(msgs)
	now := time.Now()
	for i := range msgs {
		msg := &msgs[i]
		if strings.TrimSpace(msg.Text) == "" {
			continue // skip empty/protocol messages
		}
		out.WriteString(messageBlockAt(prev, msg, now, messageWrapWidth, group, msg == last))
		out.WriteString("\n")
		prev = msg
	}
	return out.String()
}

// messageWrapWidth is the message pane width the shown chat was wrapped to,
// 0 before the pane was first drawn (UI goroutine only).
var messageWrapWidth int

// paneWidth is the inner width of the message pane.
func paneWidth() int {
	_, _, w, _ := ctx.TextView.GetInnerRect()
	return w
}

// rewrapOnResize redraws the shown chat when the message pane's width no
// longer matches the width its messages were wrapped to (terminal resized,
// first draw). Called after every draw.
func rewrapOnResize() {
	if ctx.TextView == nil || len(ctx.CurRegions) == 0 {
		return
	}
	if w := paneWidth(); w > 0 && w != messageWrapWidth {
		messageWrapWidth = w
		msgs := ctx.CurRegions
		go ctx.App.QueueUpdateDraw(func() { renderScreen(msgs) })
	}
}

// dropSkinTones removes emoji skin tone modifiers (U+1F3FB to U+1F3FF), which
// many terminal fonts draw as a separate square next to the emoji and which
// make the terminal and tview disagree about the width of the text.
func dropSkinTones(s string) string {
	// U+1F3FB..U+1F3FF encode in UTF-8 as F0 9F 8F BB..BF; skip scanning
	// strings that cannot contain them.
	if strings.IndexByte(s, 0xF0) < 0 {
		return s
	}
	found := false
	for _, r := range s {
		if r >= 0x1F3FB && r <= 0x1F3FF {
			found = true
			break
		}
	}
	if !found {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r >= 0x1F3FB && r <= 0x1F3FF {
			return -1
		}
		return r
	}, s)
}

// displayName puts a contact name on one line: line breaks, tabs and other
// control characters become single spaces; skin tones are dropped.
func displayName(name string) string {
	if name == "" {
		return ""
	}
	// Fast path: printable ASCII, already trimmed, no double spaces.
	// Any non-ASCII byte falls through to full Unicode normalization so
	// characters like U+2003 (em space), U+3000 (ideographic space), and
	// skin tone modifiers are normalized identically.
	clean := true
	prevSpace := true // treat leading space as dirty
	for i := 0; i < len(name); i++ {
		b := name[i]
		if b < 0x20 || b > 0x7E {
			clean = false
			break
		}
		if b == ' ' {
			if prevSpace {
				clean = false
				break
			}
			prevSpace = true
		} else {
			prevSpace = false
		}
	}
	if clean && !prevSpace {
		return name
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, dropSkinTones(name))
	return strings.Join(strings.Fields(name), " ")
}

// hangingIndent lays out a message body after a prefix of width indent so
// that every following line, whether the text broke it or it was wrapped to
// width, starts under the first character of the body. With no width known,
// or too little room, the body is left for the text view to wrap.
func hangingIndent(body string, indent, width int) string {
	if width <= 0 {
		return body
	}
	if indent > width/2 {
		indent = 4 // a very long name: do not squeeze the text
	}
	if width-indent < 10 {
		return body
	}
	var lines []string
	for _, para := range strings.Split(body, "\n") {
		wrapped := tview.WordWrap(para, width-indent)
		if len(wrapped) == 0 {
			wrapped = []string{""}
		}
		lines = append(lines, wrapped...)
	}
	return strings.Join(lines, "\n"+strings.Repeat(" ", indent))
}

// create a formatted string with regions based on message ID from a text
// message; width is the message pane width (0: unknown); mark (the status
// ticks, may be "") follows the text
func getTextMessageString(msg *messages.Message, width int, mark string) string {
	colorMe := config.Config.Colors.ChatMe
	colorContact := config.Config.Colors.ChatContact
	out := ""
	text := tview.Escape(dropSkinTones(msg.Text))
	tim := time.Unix(int64(msg.Timestamp), 0)
	time := tim.Format("02-01-06 15:04:05")
	name := "Me"
	color := colorMe
	if !msg.FromMe {
		name = displayName(msg.ContactShort)
		color = colorContact
	}
	prefix := "(" + time + ") " + name + ": "
	indent := tview.TaggedStringWidth(tview.Escape(prefix))
	text = hangingIndent(text, indent, width)
	quote := ""
	if msg.QuoteId != "" {
		// The quote goes on its own line above, starting where the text does.
		if width <= 0 || indent > width/2 {
			indent = 4
		}
		qw := 0
		if width > 0 {
			qw = width - indent
		}
		quote = strings.Repeat(" ", indent) + quoteClassic(msg, qw) + "\n"
	}
	if msg.Forwarded {
		text = "[" + config.Config.Colors.ForwardedText + "]" + text + "[-]"
	}
	if mark != "" {
		text += " " + mark + "[-]"
	}
	out += "[\""
	out += msg.Id
	out += "\"]"
	out += quote
	out += "[-::d](" + time + ") [" + color + "::b]" + tview.Escape(name) + ": [-::-]" + text
	out += "[\"\"]"
	return out
}

// formatRelativeTime formats a Unix timestamp into a WhatsApp Web–style
// relative label: "just now", "5m", "2h", "Yesterday", weekday, or "Jan 02".
func formatRelativeTime(timestamp int64) string {
	return formatRelativeTimeAt(timestamp, time.Now())
}

// formatRelativeTimeAt formats timestamp relative to now.
func formatRelativeTimeAt(timestamp int64, now time.Time) string {
	if timestamp <= 0 {
		return ""
	}
	t := time.Unix(timestamp, 0)
	diff := now.Sub(t)

	// Guard against future timestamps (clock skew / server-side drift)
	if diff < 0 {
		return "just now"
	}

	switch {
	case diff < time.Minute:
		return "just now"
	case diff < time.Hour:
		return fmt.Sprintf("%dm", int(diff.Minutes()))
	case diff < 24*time.Hour:
		// Same calendar day check
		yN, mN, dN := now.Date()
		yT, mT, dT := t.Date()
		if yN == yT && mN == mT && dN == dT {
			return fmt.Sprintf("%dh", int(diff.Hours()))
		}
		return "Yesterday"
	case diff < 48*time.Hour:
		return "Yesterday"
	case diff < 7*24*time.Hour:
		return t.Weekday().String()[:3] // "Mon", "Tue", etc.
	default:
		// Same year → "Jan 02"; an earlier year → "Jan '06" (short, so
		// chat names keep more room in the list)
		if t.Year() == now.Year() {
			return t.Format("Jan 02")
		}
		return t.Format("Jan '06")
	}
}

// chatTimeText is the right-hand cell of a chat list row: the unread count,
// if any, then the time of the last message. A muted chat gets the
// speaker-off symbol in front.
func chatTimeText(conv *messages.Conversation, muted bool) string {
	return chatTimeTextAt(conv, muted, time.Now())
}

// chatTimeTextAt is chatTimeText computed relative to now.
func chatTimeTextAt(conv *messages.Conversation, muted bool, now time.Time) string {
	prefix := ""
	if muted {
		prefix = "\U0001F507 "
	}
	ts := formatRelativeTimeAt(conv.LastMsgTime, now)
	if conv.Unread == 0 {
		return prefix + ts
	}
	unread := "([" + config.Config.Colors.UnreadCount + "]" + fmt.Sprint(conv.Unread) + "[-])"
	if ts == "" {
		return prefix + unread
	}
	return prefix + unread + " " + ts
}

// chatIsMuted reads the mute cache only, so drawing never waits on SQLite.
func chatIsMuted(conv *messages.Conversation) bool {
	return ctx.SessionManager != nil && ctx.SessionManager.IsMutedCached(conv.JID)
}

// RenderChatTable renders the status, chat and group tables from ctx.AllChats
func RenderChatTable() {
	// Snapshot current selection by JID
	var selectedStatusJID string
	var selectedChatJID string
	var selectedGroupJID string

	if rowS, _ := ctx.StatusTable.GetSelection(); rowS >= 0 && rowS < ctx.StatusTable.GetRowCount() {
		if cell := ctx.StatusTable.GetCell(rowS, 0); cell != nil {
			if ref := cell.GetReference(); ref != nil {
				selectedStatusJID = ref.(*messages.Conversation).JID
			}
		}
	}
	if rowC, _ := ctx.ChatTable.GetSelection(); rowC >= 0 && rowC < ctx.ChatTable.GetRowCount() {
		if cell := ctx.ChatTable.GetCell(rowC, 0); cell != nil {
			if ref := cell.GetReference(); ref != nil {
				selectedChatJID = ref.(*messages.Conversation).JID
			}
		}
	}
	if rowG, _ := ctx.GroupTable.GetSelection(); rowG >= 0 && rowG < ctx.GroupTable.GetRowCount() {
		if cell := ctx.GroupTable.GetCell(rowG, 0); cell != nil {
			if ref := cell.GetReference(); ref != nil {
				selectedGroupJID = ref.(*messages.Conversation).JID
			}
		}
	}

	displayList := ctx.AllChats
	now := time.Now()

	// The time column (with the unread count) must stay visible, so names
	// are cut to the width left over by the widest time cell. Compute each
	// visible row's time text once instead of twice per render.
	tsWidth := 0
	timeTexts := make([]string, len(displayList))
	for i, conv := range displayList {
		if conv.IsArchived {
			continue
		}
		tt := chatTimeTextAt(conv, chatIsMuted(conv), now)
		timeTexts[i] = tt
		if w := tview.TaggedStringWidth(tt); w > tsWidth {
			tsWidth = w
		}
	}
	// Sidebar width minus the grid and table borders, the time and a space.
	nameWidth := config.Config.Ui.ChatSidebarWidth - 4 - tsWidth - 1
	if nameWidth < 8 {
		nameWidth = 8
	}

	// Keep each list where the user scrolled it. Setting the offset also
	// stops tview from following the end of a table that was empty when it
	// was first drawn, which showed the oldest chats at startup.
	offS, _ := ctx.StatusTable.GetOffset()
	offC, _ := ctx.ChatTable.GetOffset()
	offG, _ := ctx.GroupTable.GetOffset()
	defer func() {
		ctx.StatusTable.SetOffset(offS, 0)
		ctx.ChatTable.SetOffset(offC, 0)
		ctx.GroupTable.SetOffset(offG, 0)
	}()

	sIdx := 0
	cIdx := 0
	gIdx := 0

	// Indexes to restore
	newRowS := 0
	newRowC := 0
	newRowG := 0

	for i, conv := range displayList {
		// Skip archived chats
		if conv.IsArchived {
			continue
		}

		// Name cell
		name := displayName(conv.Name)
		if name == "" {
			name = conv.JID // Fallback
		}

		// Pinned indicator
		if conv.IsPinned {
			name = "📌 " + name
		}

		// Color & Split (reusing existing table cells in place)
		if conv.JID == messages.STATUSSUFFIX {
			upsertTableRow(ctx.StatusTable, sIdx, name, conv, nameWidth, tcell.ColorYellow, timeTexts[i])
			if conv.JID == selectedStatusJID {
				newRowS = sIdx
			}
			sIdx++
		} else if strings.HasSuffix(conv.JID, messages.GROUPSUFFIX) {
			upsertTableRow(ctx.GroupTable, gIdx, name, conv, nameWidth, tcell.ColorNames[config.Config.Colors.ListGroup], timeTexts[i])
			if conv.JID == selectedGroupJID {
				newRowG = gIdx
			}
			gIdx++
		} else {
			upsertTableRow(ctx.ChatTable, cIdx, name, conv, nameWidth, tcell.ColorNames[config.Config.Colors.ListContact], timeTexts[i])
			if conv.JID == selectedChatJID {
				newRowC = cIdx
			}
			cIdx++
		}
	}

	trimTableRows(ctx.StatusTable, sIdx)
	trimTableRows(ctx.ChatTable, cIdx)
	trimTableRows(ctx.GroupTable, gIdx)

	// Restore selection — guard prevents SetSelectionChangedFunc from
	// firing SetDisplayedChat during this programmatic Select().
	ctx.RenderingList = true
	if ctx.StatusTable.GetRowCount() > 0 {
		ctx.StatusTable.Select(newRowS, 0)
	}

	if ctx.ChatTable.GetRowCount() > 0 {
		ctx.ChatTable.Select(newRowC, 0)
	}

	if ctx.GroupTable.GetRowCount() > 0 {
		ctx.GroupTable.Select(newRowG, 0)
	}
	ctx.RenderingList = false
}

// upsertTableRow updates row's existing cells in place when present, avoiding
// full table Clear() and per-row cell reallocations on every chat list refresh.
func upsertTableRow(table *tview.Table, row int, name string, conv *messages.Conversation, nameWidth int, nameColor tcell.Color, timeText string) {
	if row < table.GetRowCount() {
		nameCell := table.GetCell(row, 0)
		tsCell := table.GetCell(row, 1)
		if nameCell != nil && tsCell != nil {
			if nameCell.Text != name {
				nameCell.SetText(name)
			}
			nameCell.SetReference(conv).
				SetMaxWidth(nameWidth).
				SetTextColor(nameColor)
			if tsCell.Text != timeText {
				tsCell.SetText(timeText)
			}
			tsCell.SetTextColor(tcell.ColorDimGray)
			return
		}
	}
	cell := tview.NewTableCell(name).
		SetReference(conv).
		SetExpansion(1).
		SetMaxWidth(nameWidth).
		SetSelectable(true).
		SetTextColor(nameColor)
	tsCell := tview.NewTableCell(timeText).
		SetAlign(tview.AlignRight).
		SetSelectable(true).
		SetExpansion(0).
		SetTextColor(tcell.ColorDimGray)
	table.SetCell(row, 0, cell)
	table.SetCell(row, 1, tsCell)
}

// trimTableRows removes excess trailing rows after an incremental update.
func trimTableRows(table *tview.Table, used int) {
	for r := table.GetRowCount() - 1; r >= used; r-- {
		table.RemoveRow(r)
	}
}

// imageViewerTimeout bounds one run of show_command, so a hung viewer is
// killed instead of leaving the image request pending forever.
const imageViewerTimeout = 15 * time.Second

// renderImage runs the image viewer showCommand on path and returns what it
// writes to standard output (ANSI text). It blocks until the viewer exits or
// timeout passes, so it must run off the UI goroutine (ROADMAP row 6); the
// process is always waited for, so no zombie is left.
//
// Only files strictly inside one of dirs (the configured download and
// preview directories) are shown. Both sides are symlink-resolved and
// containment is checked with filepath.Rel (audit S-2, REVIEW-3 finding 4).
func renderImage(showCommand, path string, timeout time.Duration, dirs ...string) ([]byte, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("file not found: %v", err)
	}
	resolvedPath, err := messages.ResolveFileWithin(path, dirs...)
	if err != nil {
		return nil, err
	}

	cmdParts := strings.Fields(showCommand)
	if len(cmdParts) == 0 {
		return nil, errors.New("show_command is not configured")
	}
	cmdParts = append(cmdParts, resolvedPath)

	runCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, cmdParts[0], cmdParts[1:]...)
	// If the viewer leaves a child holding stdout open, stop waiting for it
	// shortly after the viewer itself was killed.
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if runCtx.Err() == context.DeadlineExceeded {
		return nil, fmt.Errorf("image viewer %s timed out after %s", cmdParts[0], timeout)
	}
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && len(exitErr.Stderr) > 0 {
			msg := strings.TrimSpace(string(exitErr.Stderr))
			if len(msg) > 200 {
				msg = msg[:200] + "..."
			}
			return nil, fmt.Errorf("image viewer %s: %w: %s", cmdParts[0], err, msg)
		}
		return nil, fmt.Errorf("image viewer %s: %w", cmdParts[0], err)
	}
	return out, nil
}
