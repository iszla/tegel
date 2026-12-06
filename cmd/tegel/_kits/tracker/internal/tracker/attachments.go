package tracker

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/iszla/tegel/modules/files"
	"github.com/iszla/tegel/modules/tenant"
)

// Attachment is a file attached to a task.
type Attachment struct {
	ID, TaskID, Name, ContentType, Author string
	Size                                  int64
	Created                               time.Time
}

// MaxAttachmentBytes is the largest file the upload endpoint accepts.
const MaxAttachmentBytes = 25 << 20

// maxUploadFiles is the number of files one upload request may carry.
const maxUploadFiles = 10

func attachmentKey(tenantID, id string) string { return tenantID + "/" + id }

var errNoAttachments = fmt.Errorf("%w: attachments aren't set up (Deps.Attachments)", ErrInvalid)

// Attach stores a file on a task. The caller needs PermEdit on its
// project. The file is written before the row, so a failed write leaves
// no row; a failed insert leaves an orphan file, removed at once.
func (t *Tracker) Attach(ctx context.Context, idOrKey, name, contentType string, r io.Reader) (Attachment, error) {
	if t.files == nil {
		return Attachment{}, errNoAttachments
	}
	if strings.TrimSpace(name) == "" {
		return Attachment{}, fmt.Errorf("%w: a file needs a name", ErrInvalid)
	}
	name = files.SafeName(strings.TrimSpace(name))
	if name == "" || name == "." {
		return Attachment{}, fmt.Errorf("%w: a file needs a name", ErrInvalid)
	}
	if err := t.ensure(ctx); err != nil {
		return Attachment{}, err
	}
	tenantID := tenant.From(ctx)
	task, err := t.visible(ctx, t.db, tenantID, idOrKey)
	if err != nil {
		return Attachment{}, err
	}
	if err := t.can(ctx, t.db, PermEdit, projectScope(task.ProjectID)); err != nil {
		return Attachment{}, err
	}
	a := Attachment{ID: newID("att_"), TaskID: task.ID, Name: name, ContentType: contentType, Author: actor(ctx), Created: time.UnixMilli(t.millis())}
	if a.ContentType == "" {
		a.ContentType = files.ContentType(name)
	}
	info, err := t.files.Write(ctx, attachmentKey(tenantID, a.ID), r)
	if err != nil {
		return Attachment{}, err
	}
	a.Size = info.Size
	err = t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		r, err := t.visible(ctx, tx, tenantID, task.ID)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, t.q(`INSERT INTO tracker_attachments (tenant_id, id, task_id, name, content_type, size, author, created_ms)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`), tenantID, a.ID, r.ID, a.Name, a.ContentType, a.Size, a.Author, a.Created.UnixMilli()); err != nil {
			return err
		}
		if _, err := t.record(ctx, tx, r, "attachment", "", a.Name); err != nil {
			return err
		}
		return t.announceComments(ctx, tx, r)
	})
	if err != nil {
		_ = t.files.Delete(ctx, attachmentKey(tenantID, a.ID))
		return Attachment{}, err
	}
	return a, nil
}

const attachmentColumns = `id, task_id, name, content_type, size, author, created_ms`

func scanAttachment(s scanner) (Attachment, error) {
	var a Attachment
	var created int64
	err := s.Scan(&a.ID, &a.TaskID, &a.Name, &a.ContentType, &a.Size, &a.Author, &created)
	a.Created = time.UnixMilli(created)
	return a, err
}

// Attachments are a visible task's files, oldest first.
func (t *Tracker) Attachments(ctx context.Context, idOrKey string) ([]Attachment, error) {
	if err := t.ensure(ctx); err != nil {
		return nil, err
	}
	tenantID := tenant.From(ctx)
	task, err := t.visible(ctx, t.db, tenantID, idOrKey)
	if err != nil {
		return nil, err
	}
	rows, err := t.db.QueryContext(ctx, t.q(`SELECT `+attachmentColumns+` FROM tracker_attachments WHERE tenant_id = $1 AND task_id = $2 ORDER BY created_ms, id`), tenantID, task.ID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Attachment{}
	for rows.Next() {
		a, err := scanAttachment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// attachment loads an attachment on a task the caller can see.
func (t *Tracker) attachment(ctx context.Context, q querier, tenantID, id string) (Attachment, row, error) {
	a, err := scanAttachment(q.QueryRowContext(ctx, t.q(`SELECT `+attachmentColumns+` FROM tracker_attachments WHERE tenant_id = $1 AND id = $2`), tenantID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return a, row{}, ErrNotFound
	}
	if err != nil {
		return a, row{}, err
	}
	task, err := t.visible(ctx, q, tenantID, a.TaskID)
	return a, task, err
}

// OpenAttachment opens a file on a task the caller can see; close it.
func (t *Tracker) OpenAttachment(ctx context.Context, id string) (Attachment, *os.File, error) {
	if t.files == nil {
		return Attachment{}, nil, errNoAttachments
	}
	if err := t.ensure(ctx); err != nil {
		return Attachment{}, nil, err
	}
	tenantID := tenant.From(ctx)
	a, _, err := t.attachment(ctx, t.db, tenantID, id)
	if err != nil {
		return a, nil, err
	}
	f, err := t.files.Open(attachmentKey(tenantID, a.ID))
	if errors.Is(err, os.ErrNotExist) {
		return a, nil, ErrNotFound
	}
	return a, f, err
}

// DeleteAttachment removes a file: the caller's own, or any with
// PermManage on the project.
func (t *Tracker) DeleteAttachment(ctx context.Context, id string) error {
	if t.files == nil {
		return errNoAttachments
	}
	err := t.tx(ctx, func(tx *sql.Tx, tenantID string) error {
		a, task, err := t.attachment(ctx, tx, tenantID, id)
		if err != nil {
			return err
		}
		if a.Author != actor(ctx) {
			if err := t.can(ctx, tx, PermManage, projectScope(task.ProjectID)); err != nil {
				return err
			}
		} else if err := t.can(ctx, tx, PermEdit, projectScope(task.ProjectID)); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, t.q(`DELETE FROM tracker_attachments WHERE tenant_id = $1 AND id = $2`), tenantID, id); err != nil {
			return err
		}
		if _, err := t.record(ctx, tx, task, "attachment", a.Name, ""); err != nil {
			return err
		}
		return t.announceComments(ctx, tx, task)
	})
	if err != nil {
		return err
	}
	return t.files.Delete(ctx, attachmentKey(tenant.From(ctx), id))
}
