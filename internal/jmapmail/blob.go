package jmapmail

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
	"github.com/monperrus/jmap-proxy-go/internal/store"
)

// BlobBackend implements jmapserver.BlobBackend. Uploaded content is
// content-addressed (blobId = sha256 hex) and stored in Store; downloads
// try resolving blobId as an existing Email's own id first (fetching its
// raw RFC 5322 content live from IMAP) before falling back to the blob
// store, so an Email's blobId (see fromIMAPEmail) needs no separate
// upload step to become downloadable.
type BlobBackend struct {
	Store   *store.Store
	Connect func(ctx context.Context, accountID string) (*imapsync.Conn, error)
}

func blobIDForContent(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func (b *BlobBackend) Upload(ctx context.Context, accountID string, content []byte, contentType string) (string, error) {
	blobID := blobIDForContent(content)
	if err := b.Store.PutBlob(ctx, accountID, blobID, content, contentType); err != nil {
		return "", err
	}
	return blobID, nil
}

func (b *BlobBackend) Download(ctx context.Context, accountID, blobID string) (content []byte, contentType string, found bool, err error) {
	conn, cerr := b.Connect(ctx, accountID)
	if cerr == nil {
		defer conn.Close()
	}
	return resolveBlob(ctx, b.Store, conn, accountID, blobID)
}

// resolveBlob tries blobID as an existing Email's own id first (fetching
// its raw RFC 5322 content live from IMAP via conn, which may be nil if
// unavailable - a resolve failure there just falls through), then falls
// back to the uploaded-blob store.
func resolveBlob(ctx context.Context, s *store.Store, conn *imapsync.Conn, accountID, blobID string) (content []byte, contentType string, found bool, err error) {
	if conn != nil {
		if mailboxName, uid, derr := decodeEmailID(blobID); derr == nil {
			if raw, ferr := conn.FetchRaw(mailboxName, uid); ferr == nil {
				return raw, "message/rfc822", true, nil
			}
		}
		if mailboxName, uid, partID, derr := decodePartBlobID(blobID); derr == nil {
			if part, ferr := conn.FetchPart(mailboxName, uid, partID); ferr == nil {
				return part, "application/octet-stream", true, nil
			}
		}
	}

	blob, err := s.GetBlob(ctx, accountID, blobID)
	if err != nil {
		if err == store.ErrNotFound {
			return nil, "", false, nil
		}
		return nil, "", false, err
	}
	return blob.Content, blob.Type, true, nil
}
