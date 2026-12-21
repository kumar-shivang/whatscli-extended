// SPDX-License-Identifier: AGPL-3.0-only

package messages

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/PalWorks/whatscli/config"
	_ "github.com/mattn/go-sqlite3"
)

// MessageDatabase stores messages and contact data in SQLite
type MessageDatabase struct {
	db *sql.DB
}

// Init initializes the message database with a file-based SQLite connection.
func (md *MessageDatabase) Init() error {
	dbPath := config.GetSessionFilePath() + "_meta.db"
	db, err := sql.Open("sqlite3", dbPath+"?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000")
	if err != nil {
		return fmt.Errorf("failed to open metadata db: %w", err)
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	return md.InitWithDB(db)
}

// schemaVersion is bumped whenever InitWithDB adds or alters columns/indexes.
const schemaVersion = 1

// InitWithDB initializes the database schema using the provided *sql.DB.
// This allows tests to inject an in-memory SQLite instance.
func (md *MessageDatabase) InitWithDB(db *sql.DB) error {
	md.db = db

	// Skip repeated ALTER TABLE attempts once the DB is at schemaVersion.
	var ver int
	if err := md.db.QueryRow("PRAGMA user_version").Scan(&ver); err != nil {
		return fmt.Errorf("failed to read schema user_version: %w", err)
	}
	if ver >= schemaVersion {
		return nil
	}

	_, err := md.db.Exec(`
	CREATE TABLE IF NOT EXISTS conversations (
		jid TEXT PRIMARY KEY,
		name TEXT,
		last_msg_time INTEGER,
		preview TEXT,
		unread INTEGER,
		is_pinned BOOLEAN
	);
	`)
	if err != nil {
		return fmt.Errorf("failed to create conversations table: %w", err)
	}

	// Backward-compatible migration: add is_archived column for existing databases.
	if err := md.addColumnIfMissing("conversations", "is_archived", "BOOLEAN DEFAULT 0"); err != nil {
		return err
	}

	_, err = md.db.Exec(`
	CREATE TABLE IF NOT EXISTS messages (
		id TEXT PRIMARY KEY,
		chat_id TEXT,
		contact_id TEXT,
		contact_name TEXT,
		contact_short TEXT,
		timestamp INTEGER,
		from_me BOOLEAN,
		forwarded BOOLEAN,
		text TEXT
	);
	CREATE INDEX IF NOT EXISTS idx_messages_chat_id ON messages(chat_id);
	CREATE INDEX IF NOT EXISTS idx_messages_chat_ts ON messages(chat_id, timestamp);
	`)
	if err != nil {
		return fmt.Errorf("failed to create messages table: %w", err)
	}

	// Backward-compatible migration: media metadata columns (Phase 2a).
	// Existing rows receive the defaults, so old databases keep working and
	// pre-migration messages simply report "not a downloadable message".
	mediaColumns := []struct{ name, def string }{
		{"media_kind", "TEXT NOT NULL DEFAULT ''"},
		{"mime_type", "TEXT NOT NULL DEFAULT ''"},
		{"file_name", "TEXT NOT NULL DEFAULT ''"},
		{"media_proto", "BLOB"},
	}
	for _, col := range mediaColumns {
		if err := md.addColumnIfMissing("messages", col.name, col.def); err != nil {
			return err
		}
	}

	// Backward-compatible migration: where the media of a message was last
	// saved, so a repeat download reuses the file (ROADMAP row 9). NULL until
	// the first download; older binaries ignore it.
	if err := md.addColumnIfMissing("messages", "local_path", "TEXT"); err != nil {
		return err
	}

	// Backward-compatible migration: the status of our own messages (sent,
	// delivered, read; receipts.go). 0 for received and older messages.
	if err := md.addColumnIfMissing("messages", "status", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}

	// Backward-compatible migration: replies (quotes.go). Empty when the
	// message is not a reply.
	for _, col := range []string{"quote_id", "quote_sender", "quote_text"} {
		if err := md.addColumnIfMissing("messages", col, "TEXT NOT NULL DEFAULT ''"); err != nil {
			return err
		}
	}

	if _, err := md.db.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
		return fmt.Errorf("failed to set schema user_version: %w", err)
	}
	return nil
}

// addColumnIfMissing runs ALTER TABLE ... ADD COLUMN and treats SQLite's
// "duplicate column name" error as success, so the migration is idempotent.
// Any other error is returned.
func (md *MessageDatabase) addColumnIfMissing(table, column, definition string) error {
	_, err := md.db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, definition))
	if err != nil && !strings.Contains(strings.ToLower(err.Error()), "duplicate column name") {
		return fmt.Errorf("failed to add column %s.%s: %w", table, column, err)
	}
	return nil
}

// messageColumns is the column list shared by every message SELECT so that
// collectMessages can scan rows uniformly.
const messageColumns = `id, chat_id, contact_id, contact_name, contact_short, timestamp, from_me, forwarded, text,
	COALESCE(media_kind, ''), COALESCE(mime_type, ''), COALESCE(file_name, ''), media_proto,
	COALESCE(local_path, ''), COALESCE(status, 0),
	COALESCE(quote_id, ''), COALESCE(quote_sender, ''), COALESCE(quote_text, '')`

// escapeLike escapes the SQL LIKE metacharacters (%, _, \) so they are
// treated as literal characters in a LIKE ? ESCAPE '\' clause.
func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

// Close closes the underlying SQLite connection.
// Safe to call on nil or already-closed databases.
func (md *MessageDatabase) Close() error {
	if md.db != nil {
		return md.db.Close()
	}
	return nil
}

// StoreResult reports what AddMessage did with a message.
type StoreResult int

const (
	// StoreUnchanged means the message ID was already stored and nothing changed.
	StoreUnchanged StoreResult = iota
	// StoreInserted means a new row was written.
	StoreInserted
	// StoreMediaFilled means an existing row without media metadata (stored
	// before the media columns existed) received it.
	StoreMediaFilled
)

// Changed reports whether the database row was written.
func (r StoreResult) Changed() bool { return r != StoreUnchanged }

// displayMessageColumns omits the media_proto BLOB (loaded only on demand
// via GetMessage) so list and search queries do not copy binary payloads.
const displayMessageColumns = `id, chat_id, contact_id, contact_name, contact_short, timestamp, from_me, forwarded, text,
	COALESCE(media_kind, ''), COALESCE(mime_type, ''), COALESCE(file_name, ''), NULL,
	COALESCE(local_path, ''), COALESCE(status, 0),
	COALESCE(quote_id, ''), COALESCE(quote_sender, ''), COALESCE(quote_text, '')`

// sqlExecer is implemented by both *sql.DB and *sql.Tx.
type sqlExecer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

// AddMessage persists a message to SQLite. The message ID is the primary key
// and the first write wins for text, sender and timestamp. A later write of
// the same ID only fills the media columns, and only when the stored row has
// none, is in the same chat and is not revoked; it never clears or replaces
// media metadata. The result says whether a row was inserted, filled or left
// unchanged, so callers redraw only when something changed.
func (md *MessageDatabase) AddMessage(msg Message) (StoreResult, error) {
	if md.db == nil {
		return StoreUnchanged, fmt.Errorf("database not initialized")
	}
	return addMessageExec(md.db, msg)
}

// AddMessages persists a slice of messages inside a single SQLite transaction
// and returns the StoreResult and error for each element at the same index.
// When an individual statement fails, that message's error is recorded and the
// rest of the batch still commits.
func (md *MessageDatabase) AddMessages(msgs []Message) ([]StoreResult, []error, error) {
	if md.db == nil {
		return nil, nil, fmt.Errorf("database not initialized")
	}
	results := make([]StoreResult, len(msgs))
	errs := make([]error, len(msgs))
	if len(msgs) == 0 {
		return results, errs, nil
	}
	if len(msgs) == 1 {
		results[0], errs[0] = addMessageExec(md.db, msgs[0])
		return results, errs, nil
	}
	tx, err := md.db.Begin()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to begin message batch transaction: %w", err)
	}
	insertStmt, err := tx.Prepare(`
	INSERT OR IGNORE INTO messages
	(id, chat_id, contact_id, contact_name, contact_short, timestamp, from_me, forwarded, text,
	 media_kind, mime_type, file_name, media_proto, status, quote_id, quote_sender, quote_text)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		_ = tx.Rollback()
		return nil, nil, fmt.Errorf("failed to prepare message insert: %w", err)
	}
	defer insertStmt.Close()

	fillStmt, err := tx.Prepare(`
	UPDATE messages SET media_kind = ?, mime_type = ?, file_name = ?, media_proto = ?
	WHERE id = ? AND chat_id = ?
	  AND COALESCE(media_kind, '') = ''
	  AND (media_proto IS NULL OR length(media_proto) = 0)
	  AND COALESCE(text, '') <> ?
	`)
	if err != nil {
		_ = tx.Rollback()
		return nil, nil, fmt.Errorf("failed to prepare media fill update: %w", err)
	}
	defer fillStmt.Close()

	for i, msg := range msgs {
		res, err := insertStmt.Exec(
			msg.Id, msg.ChatId, msg.ContactId, msg.ContactName,
			msg.ContactShort, msg.Timestamp, msg.FromMe, msg.Forwarded, msg.Text,
			msg.MediaKind, msg.MimeType, msg.FileName, msg.MediaProto, msg.Status,
			msg.QuoteId, msg.QuoteSender, msg.QuoteText,
		)
		if err != nil {
			errs[i] = err
			continue
		}
		n, err := res.RowsAffected()
		if err != nil {
			errs[i] = fmt.Errorf("failed to read insert result: %w", err)
			continue
		}
		if n > 0 {
			results[i] = StoreInserted
			continue
		}
		if msg.MediaKind == "" || len(msg.MediaProto) == 0 {
			continue
		}
		res, err = fillStmt.Exec(msg.MediaKind, msg.MimeType, msg.FileName, msg.MediaProto, msg.Id, msg.ChatId, RevokedText)
		if err != nil {
			errs[i] = fmt.Errorf("failed to fill media metadata: %w", err)
			continue
		}
		n, err = res.RowsAffected()
		if err != nil {
			errs[i] = fmt.Errorf("failed to read media fill result: %w", err)
			continue
		}
		if n > 0 {
			results[i] = StoreMediaFilled
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("failed to commit message batch: %w", err)
	}
	return results, errs, nil
}

func addMessageExec(exec sqlExecer, msg Message) (StoreResult, error) {
	res, err := exec.Exec(`
	INSERT OR IGNORE INTO messages
	(id, chat_id, contact_id, contact_name, contact_short, timestamp, from_me, forwarded, text,
	 media_kind, mime_type, file_name, media_proto, status, quote_id, quote_sender, quote_text)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		msg.Id, msg.ChatId, msg.ContactId, msg.ContactName,
		msg.ContactShort, msg.Timestamp, msg.FromMe, msg.Forwarded, msg.Text,
		msg.MediaKind, msg.MimeType, msg.FileName, msg.MediaProto, msg.Status,
		msg.QuoteId, msg.QuoteSender, msg.QuoteText,
	)
	if err != nil {
		return StoreUnchanged, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return StoreUnchanged, fmt.Errorf("failed to read insert result: %w", err)
	}
	if n > 0 {
		return StoreInserted, nil
	}
	if msg.MediaKind == "" || len(msg.MediaProto) == 0 {
		return StoreUnchanged, nil
	}
	// Backfill media metadata on a row stored without it (ROADMAP row 7).
	// The WHERE clause is checked atomically by SQLite, so a revoke that
	// lands between the two statements still wins.
	res, err = exec.Exec(`
	UPDATE messages SET media_kind = ?, mime_type = ?, file_name = ?, media_proto = ?
	WHERE id = ? AND chat_id = ?
	  AND COALESCE(media_kind, '') = ''
	  AND (media_proto IS NULL OR length(media_proto) = 0)
	  AND COALESCE(text, '') <> ?
	`, msg.MediaKind, msg.MimeType, msg.FileName, msg.MediaProto, msg.Id, msg.ChatId, RevokedText)
	if err != nil {
		return StoreUnchanged, fmt.Errorf("failed to fill media metadata: %w", err)
	}
	n, err = res.RowsAffected()
	if err != nil {
		return StoreUnchanged, fmt.Errorf("failed to read media fill result: %w", err)
	}
	if n > 0 {
		return StoreMediaFilled, nil
	}
	return StoreUnchanged, nil
}

// RaiseMessageStatus raises the status of our own messages ids to status
// where it is lower. It returns the chats of the messages it changed and the
// ids that are not stored (yet). Uses BEGIN IMMEDIATE so SQLite acquires the
// write lock before reading and cannot fail with SQLITE_BUSY_SNAPSHOT under
// concurrent WAL writes.
func (md *MessageDatabase) RaiseMessageStatus(ids []string, status int) (chats, missing []string, err error) {
	if md.db == nil {
		return nil, nil, fmt.Errorf("database not initialized")
	}
	if len(ids) == 0 {
		return nil, nil, nil
	}
	ctx := context.Background()
	conn, err := md.db.Conn(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to acquire db connection: %w", err)
	}
	defer conn.Close()

	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return nil, nil, fmt.Errorf("failed to begin status update transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(ctx, "ROLLBACK")
		}
	}()
	selStmt, err := conn.PrepareContext(ctx, `SELECT chat_id, from_me, COALESCE(status, 0) FROM messages WHERE id = ?`)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to prepare status select: %w", err)
	}
	defer selStmt.Close()
	updStmt, err := conn.PrepareContext(ctx, `UPDATE messages SET status = ? WHERE id = ? AND from_me = 1 AND COALESCE(status, 0) < ?`)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to prepare status update: %w", err)
	}
	defer updStmt.Close()

	seen := make(map[string]bool)
	for _, id := range ids {
		var chat string
		var fromMe bool
		var old int
		scanErr := selStmt.QueryRowContext(ctx, id).Scan(&chat, &fromMe, &old)
		if scanErr == sql.ErrNoRows {
			missing = append(missing, id)
			continue
		}
		if scanErr != nil {
			return chats, missing, fmt.Errorf("failed to read message status: %w", scanErr)
		}
		if !fromMe || old >= status {
			continue
		}
		res, execErr := updStmt.ExecContext(ctx, status, id, status)
		if execErr != nil {
			return chats, missing, fmt.Errorf("failed to update message status: %w", execErr)
		}
		if n, _ := res.RowsAffected(); n > 0 && !seen[chat] {
			seen[chat] = true
			chats = append(chats, chat)
		}
	}
	if _, err = conn.ExecContext(ctx, "COMMIT"); err != nil {
		return chats, missing, fmt.Errorf("failed to commit message status updates: %w", err)
	}
	committed = true
	return chats, missing, nil
}

// quotePreview holds only the fields needed to render a quoted reply banner,
// omitting the media_proto BLOB.
type quotePreview struct {
	ID           string
	Text         string
	FromMe       bool
	ContactID    string
	ContactShort string
}

// GetQuotePreviews fetches quote metadata for ids in chunks of 500 without
// loading media_proto blobs, eliminating N+1 GetMessage queries on chat open.
func (md *MessageDatabase) GetQuotePreviews(ids []string) (map[string]quotePreview, error) {
	if md.db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	out := make(map[string]quotePreview, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	const chunkSize = 500
	for start := 0; start < len(ids); start += chunkSize {
		end := start + chunkSize
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk))
		for i, id := range chunk {
			placeholders[i] = "?"
			args[i] = id
		}
		query := `SELECT id, text, from_me, contact_id, contact_short FROM messages WHERE id IN (` + strings.Join(placeholders, ",") + `)`
		rows, err := md.db.Query(query, args...)
		if err != nil {
			return out, fmt.Errorf("failed to query quote previews: %w", err)
		}
		for rows.Next() {
			var q quotePreview
			if err := rows.Scan(&q.ID, &q.Text, &q.FromMe, &q.ContactID, &q.ContactShort); err != nil {
				_ = rows.Close()
				return out, fmt.Errorf("failed to scan quote preview: %w", err)
			}
			out[q.ID] = q
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return out, fmt.Errorf("error iterating quote previews: %w", err)
		}
		_ = rows.Close()
	}
	return out, nil
}

// GetMessage returns a single message by ID. found is false when no row exists.
func (md *MessageDatabase) GetMessage(id string) (msg Message, found bool, err error) {
	if md.db == nil {
		return Message{}, false, fmt.Errorf("database not initialized")
	}
	rows, err := md.db.Query(`SELECT `+messageColumns+` FROM messages WHERE id = ? LIMIT 1`, id)
	if err != nil {
		return Message{}, false, fmt.Errorf("failed to query message: %w", err)
	}
	defer rows.Close()
	msgs, err := collectMessages(rows)
	if err != nil {
		return Message{}, false, err
	}
	if len(msgs) == 0 {
		return Message{}, false, nil
	}
	return msgs[0], true, nil
}

// GetOldestMessage returns the oldest stored message of a chat, used as the
// anchor for on-demand history sync requests.
func (md *MessageDatabase) GetOldestMessage(chatId string) (msg Message, found bool, err error) {
	if md.db == nil {
		return Message{}, false, fmt.Errorf("database not initialized")
	}
	rows, err := md.db.Query(`SELECT `+messageColumns+` FROM messages WHERE chat_id = ? ORDER BY timestamp ASC LIMIT 1`, chatId)
	if err != nil {
		return Message{}, false, fmt.Errorf("failed to query oldest message: %w", err)
	}
	defer rows.Close()
	msgs, err := collectMessages(rows)
	if err != nil {
		return Message{}, false, err
	}
	if len(msgs) == 0 {
		return Message{}, false, nil
	}
	return msgs[0], true, nil
}

// NthTimestampBefore returns the timestamp of the n-th newest message of a
// chat older than before, or 0 when the chat has fewer than n such messages.
func (md *MessageDatabase) NthTimestampBefore(chatId string, before uint64, n int) (uint64, error) {
	if md.db == nil {
		return 0, fmt.Errorf("database not initialized")
	}
	if n <= 0 {
		return before, nil
	}
	var ts uint64
	err := md.db.QueryRow(`SELECT timestamp FROM messages WHERE chat_id = ? AND timestamp < ?
		ORDER BY timestamp DESC LIMIT 1 OFFSET ?`, chatId, before, n-1).Scan(&ts)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("failed to page messages: %w", err)
	}
	return ts, nil
}

// GetLatestMessages returns up to limit newest messages for chatId, ordered
// oldest-first, omitting media_proto blobs. Uses a single indexed query.
func (md *MessageDatabase) GetLatestMessages(chatId string, limit int) ([]Message, error) {
	if md.db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if limit <= 0 {
		return []Message{}, nil
	}
	rows, err := md.db.Query(`
		SELECT `+displayMessageColumns+`
		FROM messages
		WHERE chat_id = ?
		ORDER BY timestamp DESC, id DESC
		LIMIT ?`, chatId, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to query latest messages: %w", err)
	}
	defer rows.Close()
	msgs, err := collectMessages(rows)
	if err != nil {
		return msgs, err
	}
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	return msgs, nil
}

// GetMessagesBeforeKey returns up to limit messages strictly before
// (beforeTS, beforeID) for keyset pagination, ordered oldest-first and
// omitting media_proto blobs.
func (md *MessageDatabase) GetMessagesBeforeKey(chatId string, beforeTS uint64, beforeID string, limit int) ([]Message, error) {
	if md.db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if limit <= 0 {
		return []Message{}, nil
	}
	rows, err := md.db.Query(`
		SELECT `+displayMessageColumns+`
		FROM messages
		WHERE chat_id = ? AND (timestamp < ? OR (timestamp = ? AND id < ?))
		ORDER BY timestamp DESC, id DESC
		LIMIT ?`, chatId, beforeTS, beforeTS, beforeID, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to query messages before key: %w", err)
	}
	defer rows.Close()
	msgs, err := collectMessages(rows)
	if err != nil {
		return msgs, err
	}
	for i, j := 0, len(msgs)-1; i < j; i, j = i+1, j-1 {
		msgs[i], msgs[j] = msgs[j], msgs[i]
	}
	return msgs, nil
}

// GetMessagesAfterKey returns up to limit messages strictly after
// (afterTS, afterID) for keyset pagination, ordered oldest-first and omitting
// media_proto blobs.
func (md *MessageDatabase) GetMessagesAfterKey(chatId string, afterTS uint64, afterID string, limit int) ([]Message, error) {
	if md.db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if limit <= 0 {
		return []Message{}, nil
	}
	rows, err := md.db.Query(`
		SELECT `+displayMessageColumns+`
		FROM messages
		WHERE chat_id = ? AND (timestamp > ? OR (timestamp = ? AND id > ?))
		ORDER BY timestamp ASC, id ASC
		LIMIT ?`, chatId, afterTS, afterTS, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to query messages after key: %w", err)
	}
	defer rows.Close()
	return collectMessages(rows)
}

// GetMessagesSince returns a chat's messages at or after since, oldest first.
// It omits media_proto blobs, which are loaded on demand by GetMessage.
func (md *MessageDatabase) GetMessagesSince(chatId string, since uint64) ([]Message, error) {
	if md.db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	rows, err := md.db.Query(`SELECT `+displayMessageColumns+` FROM messages WHERE chat_id = ? AND timestamp >= ? ORDER BY timestamp ASC`, chatId, since)
	if err != nil {
		return nil, fmt.Errorf("failed to query messages: %w", err)
	}
	defer rows.Close()

	return collectMessages(rows)
}

// GetRecentIncomingIDsForLatestSender finds the sender of the newest incoming
// (from_me = 0) message in chatId and returns up to limit newest incoming
// message IDs from that sender, without loading message bodies or media blobs.
func (md *MessageDatabase) GetRecentIncomingIDsForLatestSender(chatId string, limit int) (sender string, ids []string, err error) {
	if md.db == nil {
		return "", nil, fmt.Errorf("database not initialized")
	}
	if limit <= 0 {
		return "", nil, nil
	}
	err = md.db.QueryRow(`
		SELECT contact_id
		FROM messages
		WHERE chat_id = ? AND from_me = 0
		ORDER BY timestamp DESC LIMIT 1`, chatId).Scan(&sender)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, fmt.Errorf("failed to query latest incoming sender: %w", err)
	}

	rows, err := md.db.Query(`
		SELECT id
		FROM messages
		WHERE chat_id = ? AND from_me = 0 AND contact_id = ?
		ORDER BY timestamp DESC LIMIT ?`, chatId, sender, limit)
	if err != nil {
		return "", nil, fmt.Errorf("failed to query recent incoming message ids: %w", err)
	}
	defer rows.Close()

	ids = make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return sender, ids, fmt.Errorf("failed to scan message id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return sender, ids, fmt.Errorf("error iterating message ids: %w", err)
	}
	return sender, ids, nil
}

// CountMessages returns the number of stored messages for a chat.
func (md *MessageDatabase) CountMessages(chatId string) (int, error) {
	if md.db == nil {
		return 0, fmt.Errorf("database not initialized")
	}
	var n int
	if err := md.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE chat_id = ?`, chatId).Scan(&n); err != nil {
		return 0, fmt.Errorf("failed to count messages: %w", err)
	}
	return n, nil
}

// RevokedText replaces the text of a message deleted for everyone.
const RevokedText = "[message revoked]"

// MarkMessageRevoked replaces a message's text and clears its media metadata
// and saved download path (the file itself is left on disk).
// The row must match both the message ID and the chat, so a revoke can never
// reach a message in another chat. Returns true when a row was updated.
func (md *MessageDatabase) MarkMessageRevoked(chatID, id string) (bool, error) {
	if md.db == nil {
		return false, fmt.Errorf("database not initialized")
	}
	res, err := md.db.Exec(`UPDATE messages SET text = ?, media_kind = '', mime_type = '', file_name = '', media_proto = NULL, local_path = NULL WHERE id = ? AND chat_id = ?`, RevokedText, id, chatID)
	if err != nil {
		return false, fmt.Errorf("failed to mark message revoked: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to read revoke result: %w", err)
	}
	return n > 0, nil
}

// UpdateMessageText replaces the text of a stored message after an edit. The
// row must match the message ID and the chat, and a revoked message is never
// changed. Returns true when a row was updated.
func (md *MessageDatabase) UpdateMessageText(chatID, id, text string) (bool, error) {
	if md.db == nil {
		return false, fmt.Errorf("database not initialized")
	}
	res, err := md.db.Exec(`UPDATE messages SET text = ? WHERE id = ? AND chat_id = ? AND COALESCE(text, '') <> ?`, text, id, chatID, RevokedText)
	if err != nil {
		return false, fmt.Errorf("failed to update message text: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to read update result: %w", err)
	}
	return n > 0, nil
}

// DeleteMessage removes a stored message. The row must match both the message
// ID and the chat. Returns true when a row was deleted.
func (md *MessageDatabase) DeleteMessage(chatID, id string) (bool, error) {
	if md.db == nil {
		return false, fmt.Errorf("database not initialized")
	}
	res, err := md.db.Exec(`DELETE FROM messages WHERE id = ? AND chat_id = ?`, id, chatID)
	if err != nil {
		return false, fmt.Errorf("failed to delete message: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to read delete result: %w", err)
	}
	return n > 0, nil
}

// SetLocalPath records where a message's media was saved, so a later download
// can reuse the file. Scoped by chat like MarkMessageRevoked, and a revoked
// message is never given a path. Returns true when a row was updated.
func (md *MessageDatabase) SetLocalPath(chatID, id, localPath string) (bool, error) {
	if md.db == nil {
		return false, fmt.Errorf("database not initialized")
	}
	res, err := md.db.Exec(`UPDATE messages SET local_path = ? WHERE id = ? AND chat_id = ? AND COALESCE(text, '') <> ?`,
		localPath, id, chatID, RevokedText)
	if err != nil {
		return false, fmt.Errorf("failed to record download path: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to read download path result: %w", err)
	}
	return n > 0, nil
}

// GetLatestMessage returns the newest stored message of a chat. found is false
// when the chat has none.
func (md *MessageDatabase) GetLatestMessage(chatId string) (msg Message, found bool, err error) {
	if md.db == nil {
		return Message{}, false, fmt.Errorf("database not initialized")
	}
	rows, err := md.db.Query(`SELECT `+messageColumns+` FROM messages WHERE chat_id = ? ORDER BY timestamp DESC LIMIT 1`, chatId)
	if err != nil {
		return Message{}, false, fmt.Errorf("failed to query latest message: %w", err)
	}
	defer rows.Close()
	msgs, err := collectMessages(rows)
	if err != nil || len(msgs) == 0 {
		return Message{}, false, err
	}
	return msgs[0], true, nil
}

// ApplyContactImportUpdates updates names of existing conversations (using
// ON CONFLICT(jid) DO UPDATE SET name=excluded.name so concurrent preview,
// timestamp, unread, pinned, and archived updates are never clobbered) and
// inserts new conversations with INSERT OR IGNORE, all in one transaction.
func (md *MessageDatabase) ApplyContactImportUpdates(nameUpdates []Conversation, newConvs []Conversation) error {
	if len(nameUpdates) == 0 && len(newConvs) == 0 {
		return nil
	}
	if md.db == nil {
		return fmt.Errorf("database not initialized")
	}
	tx, err := md.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin contact import transaction: %w", err)
	}
	if len(nameUpdates) > 0 {
		updStmt, err := tx.Prepare(`
		INSERT INTO conversations (jid, name, last_msg_time, preview, unread, is_pinned, is_archived)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(jid) DO UPDATE SET name = excluded.name`)
		if err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("failed to prepare conversation name update: %w", err)
		}
		for _, c := range nameUpdates {
			if _, err := updStmt.Exec(c.JID, c.Name, c.LastMsgTime, c.Preview, c.Unread, c.IsPinned, c.IsArchived); err != nil {
				_ = updStmt.Close()
				_ = tx.Rollback()
				return fmt.Errorf("failed to update conversation name %s: %w", c.JID, err)
			}
		}
		_ = updStmt.Close()
	}
	if len(newConvs) > 0 {
		insStmt, err := tx.Prepare(`
		INSERT OR IGNORE INTO conversations (jid, name, last_msg_time, preview, unread, is_pinned, is_archived)
		VALUES (?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("failed to prepare conversation insert: %w", err)
		}
		for _, c := range newConvs {
			if _, err := insStmt.Exec(c.JID, c.Name, c.LastMsgTime, c.Preview, c.Unread, c.IsPinned, c.IsArchived); err != nil {
				_ = insStmt.Close()
				_ = tx.Rollback()
				return fmt.Errorf("failed to insert conversation %s: %w", c.JID, err)
			}
		}
		_ = insStmt.Close()
	}
	return tx.Commit()
}

// UpsertConversations updates or inserts multiple conversations in a single transaction.
func (md *MessageDatabase) UpsertConversations(convs []Conversation) error {
	if len(convs) == 0 {
		return nil
	}
	if len(convs) == 1 {
		return md.UpsertConversation(convs[0])
	}
	if md.db == nil {
		return fmt.Errorf("database not initialized")
	}
	tx, err := md.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin conversation batch transaction: %w", err)
	}
	stmt, err := tx.Prepare(`
	INSERT INTO conversations (jid, name, last_msg_time, preview, unread, is_pinned, is_archived)
	VALUES (?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(jid) DO UPDATE SET
		name=excluded.name,
		last_msg_time=excluded.last_msg_time,
		preview=excluded.preview,
		unread=excluded.unread,
		is_pinned=excluded.is_pinned,
		is_archived=excluded.is_archived;
	`)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("failed to prepare conversation upsert: %w", err)
	}
	defer stmt.Close()
	for _, c := range convs {
		if _, err := stmt.Exec(c.JID, c.Name, c.LastMsgTime, c.Preview, c.Unread, c.IsPinned, c.IsArchived); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("failed to upsert conversation %s: %w", c.JID, err)
		}
	}
	return tx.Commit()
}

// UpsertConversation updates or inserts a conversation
func (md *MessageDatabase) UpsertConversation(c Conversation) error {
	_, err := md.db.Exec(`
	INSERT INTO conversations (jid, name, last_msg_time, preview, unread, is_pinned, is_archived)
	VALUES (?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(jid) DO UPDATE SET
		name=excluded.name,
		last_msg_time=excluded.last_msg_time,
		preview=excluded.preview,
		unread=excluded.unread,
		is_pinned=excluded.is_pinned,
		is_archived=excluded.is_archived;
	`, c.JID, c.Name, c.LastMsgTime, c.Preview, c.Unread, c.IsPinned, c.IsArchived)
	return err
}

// DeleteEmptyConversations removes 1:1 chat rows that have no stored message,
// no time, no unread count and no pin: contact entries that older versions
// stored as "New chat" (ROADMAP row 33). Groups are kept. Idempotent.
func (md *MessageDatabase) DeleteEmptyConversations() (int64, error) {
	if md.db == nil {
		return 0, fmt.Errorf("database not initialized")
	}
	res, err := md.db.Exec(`
	DELETE FROM conversations
	WHERE jid NOT LIKE '%@g.us'
	  AND COALESCE(last_msg_time, 0) = 0
	  AND COALESCE(unread, 0) = 0
	  AND NOT COALESCE(is_pinned, 0)
	  AND NOT EXISTS (SELECT 1 FROM messages m WHERE m.chat_id = conversations.jid)`)
	if err != nil {
		return 0, fmt.Errorf("delete empty conversations: %w", err)
	}
	return res.RowsAffected()
}

// GetConversations retrieves all conversations from the DB
func (md *MessageDatabase) GetConversations() ([]Conversation, error) {
	rows, err := md.db.Query("SELECT jid, name, last_msg_time, preview, unread, is_pinned, is_archived FROM conversations")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var convs []Conversation
	for rows.Next() {
		var c Conversation
		if err := rows.Scan(&c.JID, &c.Name, &c.LastMsgTime, &c.Preview, &c.Unread, &c.IsPinned, &c.IsArchived); err != nil {
			return nil, err
		}
		convs = append(convs, c)
	}
	return convs, rows.Err()
}

// GetMessages retrieves all messages for a chat.
// Returns the messages and any error encountered during the query.
func (md *MessageDatabase) GetMessages(chatId string) ([]Message, error) {
	if md.db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	rows, err := md.db.Query(`SELECT `+messageColumns+` FROM messages WHERE chat_id = ? ORDER BY timestamp ASC`, chatId)
	if err != nil {
		return nil, fmt.Errorf("failed to query messages: %w", err)
	}
	defer rows.Close()

	return collectMessages(rows)
}

// SearchMessages searches for messages containing the keyword.
// If chatId is non-empty, results are scoped to that chat; otherwise all chats are searched.
// Results are returned newest-first, capped at limit.
func (md *MessageDatabase) SearchMessages(chatId, keyword string, limit int) ([]Message, error) {
	if md.db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	if keyword == "" {
		return []Message{}, nil
	}
	likePattern := "%" + escapeLike(keyword) + "%"

	var rows *sql.Rows
	var err error
	if chatId != "" {
		rows, err = md.db.Query(`
			SELECT `+displayMessageColumns+`
			FROM messages
			WHERE chat_id = ? AND text LIKE ? ESCAPE '\'
			ORDER BY timestamp DESC LIMIT ?`, chatId, likePattern, limit)
	} else {
		rows, err = md.db.Query(`
			SELECT `+displayMessageColumns+`
			FROM messages
			WHERE text LIKE ? ESCAPE '\'
			ORDER BY timestamp DESC LIMIT ?`, likePattern, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to search messages: %w", err)
	}
	defer rows.Close()

	return collectMessages(rows)
}

// GetMessagesPaginated returns up to `limit` messages older than `beforeTimestamp` for a chat,
// ordered newest-first (so caller can reverse for display).
func (md *MessageDatabase) GetMessagesPaginated(chatId string, beforeTimestamp uint64, limit int) ([]Message, error) {
	if md.db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	rows, err := md.db.Query(`
		SELECT `+displayMessageColumns+`
		FROM messages
		WHERE chat_id = ? AND timestamp < ?
		ORDER BY timestamp DESC LIMIT ?`, chatId, beforeTimestamp, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to query paginated messages: %w", err)
	}
	defer rows.Close()

	return collectMessages(rows)
}

// collectMessages iterates over rows and scans each into a Message (audit CQ-2).
func collectMessages(rows *sql.Rows) ([]Message, error) {
	msgs := make([]Message, 0)
	for rows.Next() {
		var msg Message
		var ts int64
		if err := rows.Scan(&msg.Id, &msg.ChatId, &msg.ContactId, &msg.ContactName, &msg.ContactShort, &ts, &msg.FromMe, &msg.Forwarded, &msg.Text, &msg.MediaKind, &msg.MimeType, &msg.FileName, &msg.MediaProto, &msg.LocalPath, &msg.Status, &msg.QuoteId, &msg.QuoteSender, &msg.QuoteText); err != nil {
			return msgs, fmt.Errorf("failed to scan message row: %w", err)
		}
		msg.Timestamp = uint64(ts)
		msgs = append(msgs, msg)
	}
	if err := rows.Err(); err != nil {
		return msgs, fmt.Errorf("error iterating message rows: %w", err)
	}
	return msgs, nil
}
