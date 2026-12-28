package infolder

import (
	"database/sql"
	"errors"
	"io/fs"
	"strings"
	"syscall"
	"time"

	"github.com/gosidian/gosidian/internal/vault"
)

// The files of the IN folders that cannot be read: their permissions, an
// error of the disk. Such a file shows why (File.Error) and no longer holds
// its batch, which closes with the others; every scan tries it again, and
// once it reads it is new, in the open batch of its folder.

// unread is a file that could not be read, as it was when it was tried.
type unread struct {
	path, why   string
	size, mtime int64
}

// folderError marks the error of a folder that cannot be listed.
const folderError = "folder: "

// whyUnread is why a file or a folder cannot be read, from the error of the
// read, without the server's path. "" when the file is not at fault: it is
// gone, or no longer a file, which the next scan sees, or the server ran out
// of something, and the next scan tries again.
func whyUnread(err error) string {
	for _, e := range []error{fs.ErrNotExist, vault.ErrNotIN, syscall.ENOTDIR, syscall.EMFILE, syscall.ENFILE, syscall.ENOMEM, syscall.EINTR} {
		if errors.Is(err, e) {
			return ""
		}
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return err.Error()
}

// retryFactor is how many times what a failed read took passes before the
// next try: a disk with a bad sector may take minutes to say so, and would
// hold every scan.
const retryFactor = 10

// inside says whether p is in one of the folders.
func inside(p string, folders map[string]string) bool {
	if len(folders) == 0 {
		return false
	}
	for i := strings.LastIndexByte(p, '/'); i > 0; i = strings.LastIndexByte(p[:i], '/') {
		if _, ok := folders[p[:i]]; ok {
			return true
		}
	}
	return false
}

// joining puts files in the open batches of a project, in a transaction: a
// new batch for a group that has none.
type joining struct {
	tx      *sql.Tx
	project string
	now     time.Time
	open    map[string]Batch // by group
	touched map[string]bool  // the groups a file joined
}

func newJoining(tx *sql.Tx, project string, open map[string]Batch, now time.Time) *joining {
	return &joining{tx: tx, project: project, now: now, open: open, touched: map[string]bool{}}
}

// batch is the id of a group's open batch, for a file that joins it.
func (j *joining) batch(group string) (string, error) {
	b, ok := j.open[group]
	if !ok {
		b = Batch{ID: newID(), Project: j.project, Dir: group, Opened: j.now}
		if _, err := j.tx.Exec(`INSERT INTO batches (id, project, dir, opened, last_change) VALUES (?, ?, ?, ?, ?)`,
			b.ID, j.project, group, nanos(j.now), nanos(j.now)); err != nil {
			return "", err
		}
		j.open[group] = b
	}
	j.touched[group] = true
	return b.ID, nil
}

// commit starts again the quiet time of the batches joined, and commits.
func (j *joining) commit() error {
	for g := range j.touched {
		if _, err := j.tx.Exec(`UPDATE batches SET last_change = ? WHERE id = ?`, nanos(j.now), j.open[g].ID); err != nil {
			return err
		}
	}
	return j.tx.Commit()
}

// readAgain writes the hashes of files that could not be read and now can.
// One with status error is new, in the open batch of its folder: its own may
// have closed without it. Another status is somebody's choice, and stays.
func (s *Service) readAgain(project string, back []hashed) error {
	if len(back) == 0 {
		return nil
	}
	unlock := s.lock(project)
	defer unlock()
	open, err := s.store.openBatches(project)
	if err != nil {
		return err
	}
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	tx, err := s.store.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.opts.Now()
	j := newJoining(tx, project, open, now)
	for _, h := range back {
		var status, run, batch string
		err := tx.QueryRow(`SELECT status, run, batch FROM files WHERE project = ? AND path = ? AND size = ? AND mtime = ?`,
			project, h.path, h.size, h.mtime).Scan(&status, &run, &batch)
		if errors.Is(err, sql.ErrNoRows) {
			continue // moved, or changed, meanwhile
		}
		if err != nil {
			return err
		}
		if status == StatusError || status == StatusNew {
			status, run = StatusNew, ""
			if batch, err = j.batch(groupOfPath(project, h.path)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`UPDATE files SET sha256 = ?, error = '', status = ?, run = ?, batch = ?, updated = ? WHERE project = ? AND path = ?`,
			h.sum, status, run, batch, nanos(now), project, h.path); err != nil {
			return err
		}
	}
	return j.commit()
}
