package store

import (
	"context"
	"database/sql"
	"errors"
)

// Blob is one uploaded object (RFC 8620 §6.1 "binary data").
type Blob struct {
	ID      string
	Content []byte
	Type    string
}

// PutBlob stores content under blobID, content-addressed by the caller
// (see internal/jmapserver.blobID) so a re-upload of identical bytes is a
// cheap no-op rather than a duplicate row.
func (s *Store) PutBlob(ctx context.Context, account, blobID string, content []byte, contentType string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO blobs (account, blob_id, content, size, type)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(account, blob_id) DO NOTHING`,
		account, blobID, content, len(content), contentType)
	return err
}

// GetBlob retrieves a previously uploaded blob. Returns ErrNotFound if
// blobID isn't in the store (e.g. it identifies an existing Email instead -
// see internal/jmapserver's download handler, which tries that path
// first).
func (s *Store) GetBlob(ctx context.Context, account, blobID string) (*Blob, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT blob_id, content, type FROM blobs WHERE account = ? AND blob_id = ?`, account, blobID)
	var b Blob
	err := row.Scan(&b.ID, &b.Content, &b.Type)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}
