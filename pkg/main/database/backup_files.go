package database

import (
	"database/sql"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// BackupFile is a library file of a backup target ([[backup]]): queued,
// copied (UploadedAt), and removed locally (RemovedAt).
type BackupFile struct {
	ID         uint         `db:"id"`
	CreatedAt  time.Time    `db:"created_at"`
	Target     string       `db:"target"`
	MediaGroup string       `db:"media_group"`
	Location   string       `db:"location"`
	Remote     string       `db:"remote"`
	Size       int64        `db:"size"`
	UploadedAt sql.NullTime `db:"uploaded_at"`
	RemovedAt  sql.NullTime `db:"removed_at"`
	Attempts   int          `db:"attempts"`
	LastError  string       `db:"last_error"`
}

// BackupTarget is when a backup target was first seen.
type BackupTarget struct {
	Name  string    `db:"name"`
	Since time.Time `db:"since"`
}

const backupFileColumns = "id, created_at, target, media_group, location, remote, size, uploaded_at, removed_at, attempts, last_error"

// BackupMaxAttempts is how often a failed copy is tried.
const BackupMaxAttempts = 5

// sqliteTime is a time as SQLite's current_timestamp writes it (UTC).
func sqliteTime(t time.Time) string { return t.UTC().Format("2006-01-02 15:04:05") }

// BackupTargetSince is when the target was first seen, the time it is
// first seen now.
func BackupTargetSince(name *string) string {
	ExecN("insert or ignore into backup_targets (name) values (?)", name)

	return Getdatarow[string](false, "select since from backup_targets where name = ?", name)
}

// QueueBackupFiles queues the files of a file table below root that were
// added between since ("" = ever) and until and aren't queued for the target
// yet; the number queued. table is one of the *_files tables.
func QueueBackupFiles(target, group, table, root, since string, until time.Time, limit int) int {
	like := logger.JoinStrings(strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).
		Replace(strings.TrimRight(root, `/\`)), "/%")

	q := logger.JoinStrings(
		"insert or ignore into backup_files (target, media_group, location) select ?, ?, f.location from ",
		table,
		` f where f.location like ? escape '\' and f.created_at <= ?`,
	)
	args := []any{target, group, like, sqliteTime(until)}

	if since != "" {
		q = logger.JoinStrings(q, " and f.created_at >= ?")

		args = append(args, since)
	}

	q = logger.JoinStrings(
		q,
		" and not exists (select 1 from backup_files b where b.target = ? and b.location = f.location) limit ?",
	)

	args = append(args, target, limit)

	res, err := exec(q, args)
	if err != nil {
		return 0
	}

	n, _ := res.RowsAffected()

	return int(n)
}

// PendingBackupFiles are the target's files to copy.
func PendingBackupFiles(target *string, limit *int) []BackupFile {
	return StructscanT[BackupFile](
		false,
		0,
		"select "+backupFileColumns+" from backup_files where target = ? and uploaded_at is null and attempts < ? order by id limit ?",
		target,
		BackupMaxAttempts,
		limit,
	)
}

// BackupFilesToRemove are the target's copied files to delete locally:
// copied before the time, not removed yet.
func BackupFilesToRemove(target *string, before time.Time, limit *int) []BackupFile {
	return StructscanT[BackupFile](
		false,
		0,
		"select "+backupFileColumns+" from backup_files where target = ? and uploaded_at is not null and uploaded_at <= ? and removed_at is null order by id limit ?",
		target,
		sqliteTime(before),
		limit,
	)
}

// RecentBackupFiles are the target's newest entries (the Backups page).
func RecentBackupFiles(target *string, limit *int) []BackupFile {
	return StructscanT[BackupFile](
		false,
		0,
		"select "+backupFileColumns+" from backup_files where target = ? order by coalesce(removed_at, uploaded_at, created_at) desc, id desc limit ?",
		target,
		limit,
	)
}

// BackupCounts are a target's queued, copied, removed and failed files.
type BackupCounts struct {
	Pending  int `db:"pending"`
	Uploaded int `db:"uploaded"`
	Removed  int `db:"removed"`
	Failed   int `db:"failed"`
}

// BackupCountsOf counts a target's files.
func BackupCountsOf(target *string) BackupCounts {
	c, _ := Structscan[BackupCounts](
		`select coalesce(sum(uploaded_at is null and attempts < ?), 0) as pending,
		coalesce(sum(uploaded_at is not null), 0) as uploaded,
		coalesce(sum(removed_at is not null), 0) as removed,
		coalesce(sum(uploaded_at is null and attempts >= ?), 0) as failed
		from backup_files where target = ?`, false, BackupMaxAttempts, BackupMaxAttempts, target)
	if c == nil {
		return BackupCounts{}
	}

	return *c
}

// MarkBackupUploaded records a done copy.
func MarkBackupUploaded(id *uint, remote *string, size *int64) {
	ExecN(
		"update backup_files set uploaded_at = current_timestamp, remote = ?, size = ?, last_error = '' where id = ?",
		remote,
		size,
		id,
	)
}

// MarkBackupFailed records a failed copy or removal.
func MarkBackupFailed(id *uint, msg *string) {
	ExecN("update backup_files set attempts = attempts + 1, last_error = ? where id = ?", msg, id)
}

// MarkBackupRemoved records that the local file is gone.
func MarkBackupRemoved(id *uint) {
	ExecN(
		"update backup_files set removed_at = current_timestamp, last_error = '' where id = ?",
		id,
	)
}

// DeleteBackupFile drops an entry (its local file is gone before the copy).
func DeleteBackupFile(id *uint) { ExecN("delete from backup_files where id = ?", id) }

// RetryBackupFiles lets the target's failed copies run again.
func RetryBackupFiles(target *string) {
	ExecN("update backup_files set attempts = 0 where target = ? and uploaded_at is null", target)
}

// RenameBackupTargets moves the records and start dates of renamed targets
// (old to new name). Records an earlier target of the new name left are
// dropped, else its files would count as copied; those of files only the
// backup has stay.
func RenameBackupTargets(names map[string]string) error {
	return renameEntries(names, func(exec renameExec, from, to *string) error {
		if err := exec("update backup_files set target = ? where target = ?", to, from); err != nil {
			return err
		}

		return exec("update backup_targets set name = ? where name = ?", to, from)
	}, func(exec renameExec, from, to *string) error {
		// The derived table is for MySQL, which can't read the table it
		// deletes from.
		if err := exec(
			`delete from backup_files where target = ? and (removed_at is null or location in
			(select location from (select location from backup_files where target = ?) moved))`,
			to,
			from,
		); err != nil {
			return err
		}

		return exec("delete from backup_targets where name = ?", to)
	})
}

type renameExec func(querystring string, args ...any) error

// renameEntries renames in one transaction and through a name of its own per
// entry, so that two entries can swap names. clean runs before an entry gets
// its new name.
func renameEntries(names map[string]string, move, clean func(exec renameExec, from, to *string) error) error {
	if len(names) == 0 {
		return nil
	}

	return ExecNTx(func(exec func(querystring string, args ...any) error) error {
		return renameEntriesTx(exec, names, move, clean)
	})
}

func renameEntriesTx(
	exec renameExec,
	names map[string]string,
	move, clean func(exec renameExec, from, to *string) error,
) error {
	from := slices.Sorted(maps.Keys(names))
	put := func(from, to *string) error {
		if clean != nil {
			if err := clean(exec, from, to); err != nil {
				return err
			}
		}

		return move(exec, from, to)
	}

	// Entries that get the old name of another one (or their own in another
	// case) wait under a temporary name.
	temp := make([]string, len(from))

	for i := range from {
		to := names[from[i]]
		if !slices.ContainsFunc(from, func(f string) bool { return strings.EqualFold(f, to) }) {
			continue
		}

		// A group's name keeps its type (movie_).
		prefix, _, _ := strings.Cut(from[i], "_")

		temp[i] = logger.JoinStrings(prefix, "_|rename|", strconv.Itoa(i))
		if err := move(exec, &from[i], &temp[i]); err != nil {
			return err
		}
	}

	for i := range from {
		if temp[i] != "" {
			continue
		}

		if err := put(&from[i], new(names[from[i]])); err != nil {
			return err
		}
	}

	for i := range from {
		if temp[i] == "" {
			continue
		}

		if err := put(&temp[i], new(names[from[i]])); err != nil {
			return err
		}
	}

	return nil
}

// DropLibraryFile removes the file row of a file that only the backup has
// now, and marks its item don't search and don't upgrade so it isn't
// downloaded again. table is a *_files table, parent its item's table and
// fk the column pointing to it.
func DropLibraryFile(table string, parent string, fk string, location *string) {
	ExecN(
		logger.JoinStrings(
			"update ",
			parent,
			" set dont_search = 1, dont_upgrade = 1 where id in (select ",
			fk,
			" from ",
			table,
			" where location = ?)",
		),
		location,
	)
	ExecN(logger.JoinStrings("delete from ", table, " where location = ?"), location)
}
