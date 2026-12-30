package database

import (
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// ContactMessage is a message an account sent the admin (contact_messages).
type ContactMessage struct {
	ID        uint   `db:"id"`
	CreatedAt string `db:"created_at"`
	Username  string `db:"username"`
	Reason    string `db:"reason"`
	Message   string `db:"message"`
	Done      bool   `db:"done"`
}

// AddContactMessage stores a message to the admin.
func AddContactMessage(username, reason, message *string) error {
	return ExecNErr(
		"insert into contact_messages (username, reason, message) values (?, ?, ?)",
		username,
		reason,
		message,
	)
}

// ContactMessages returns the messages, open ones first, newest first.
func ContactMessages(limit *int) []ContactMessage {
	return StructscanT[ContactMessage](
		false,
		uint(max(*limit, 0)),
		"select id, strftime('%Y-%m-%d %H:%M', created_at, 'localtime') as created_at, username, reason, message, done "+
			"from contact_messages order by done, created_at desc limit ?",
		limit,
	)
}

// OpenContactMessages counts the messages not marked done.
func OpenContactMessages() int {
	return Getdatarow[int](false, "select count() from contact_messages where done = 0")
}

// RecentContactMessages counts what an account sent in the last hour.
func RecentContactMessages(username *string) int {
	return Getdatarow[int](
		false,
		"select count() from contact_messages where username = ? and created_at >= datetime('now', '-1 hour')",
		username,
	)
}

// SetContactMessageDone marks a message done or open again.
func SetContactMessageDone(id *uint, done *bool) {
	ExecN("update contact_messages set done = ? where id = ?", done, id)
}

// DeleteContactMessage removes a message.
func DeleteContactMessage(id *uint) {
	ExecN("delete from contact_replies where message_id = ?", id)
	ExecN("delete from contact_messages where id = ?", id)
}

// ContactReply is an answer in the conversation of a message.
type ContactReply struct {
	ID        uint   `db:"id"`
	CreatedAt string `db:"created_at"`
	MessageID uint   `db:"message_id"`
	Username  string `db:"username"`
	FromAdmin bool   `db:"from_admin"`
	Message   string `db:"message"`
}

// AddContactReply adds an answer to a message: an admin's reply, or the
// account's follow-up, which opens the message again.
func AddContactReply(messageID *uint, username *string, fromAdmin *bool, text *string) error {
	if err := ExecNErr(
		"insert into contact_replies (message_id, username, from_admin, message) values (?, ?, ?, ?)",
		messageID,
		username,
		fromAdmin,
		text,
	); err != nil {
		return err
	}

	if !*fromAdmin {
		ExecN("update contact_messages set done = 0 where id = ?", messageID)
	}

	return nil
}

// ContactRepliesOf returns the answers of the messages, by message.
func ContactRepliesOf(ids []uint) map[uint][]ContactReply {
	out := make(map[uint][]ContactReply)
	if len(ids) == 0 {
		return out
	}

	args := make([]any, len(ids))
	for idIndex := range ids {
		args[idIndex] = &ids[idIndex]
	}

	items := StructscanT[ContactReply](false, 64, logger.JoinStrings(
		"select id, strftime('%Y-%m-%d %H:%M', created_at, 'localtime') as created_at, ",
		"message_id, username, from_admin, message from contact_replies where message_id in (?",
		strings.Repeat(",?", len(ids)-1),
		") order by id",
	), args...)
	for itemIndex := range items {
		r := items[itemIndex]

		out[r.MessageID] = append(out[r.MessageID], r)
	}

	return out
}

// ContactMessagesOf returns an account's messages, newest first.
func ContactMessagesOf(username *string, limit *int) []ContactMessage {
	return StructscanT[ContactMessage](
		false,
		uint(max(*limit, 0)),
		"select id, strftime('%Y-%m-%d %H:%M', created_at, 'localtime') as created_at, username, reason, message, done "+
			"from contact_messages where username = ? order by created_at desc limit ?",
		username,
		limit,
	)
}

// GetContactMessage returns one message (nil when it's gone).
func GetContactMessage(id *uint) *ContactMessage {
	r := StructscanT[ContactMessage](
		false,
		1,
		"select id, created_at, username, reason, message, done from contact_messages where id = ?",
		id,
	)
	if len(r) == 0 {
		return nil
	}

	return &r[0]
}
