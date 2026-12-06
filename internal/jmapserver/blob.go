package jmapserver

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strconv"
)

// BlobBackend stores and retrieves the binary data behind a JMAP blobId
// (RFC 8620 §6.1). Both endpoints require Basic auth (see requireBasicAuth)
// - jmap-perl historically shipped its download endpoint without auth
// (README.md's "Non-goals"/checklist calls this out explicitly); don't
// repeat that here.
type BlobBackend interface {
	Upload(ctx context.Context, accountID string, content []byte, contentType string) (blobID string, err error)
	Download(ctx context.Context, accountID, blobID string) (content []byte, contentType string, found bool, err error)
}

// uploadResponse is RFC 8620 §6.1's response body for POST /upload/{accountId}.
type uploadResponse struct {
	AccountID string `json:"accountId"`
	BlobID    string `json:"blobId"`
	Type      string `json:"type"`
	Size      int    `json:"size"`
}

// UploadHandler implements POST /upload/{accountId}.
func (s *Server) UploadHandler(maxSize int64) http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request, username string) {
		accountID := r.PathValue("accountId")
		if accountID != username {
			writeProblem(w, problem("notFound", http.StatusNotFound, "no such account"))
			return
		}
		if scopeFromRequest(r) == ScopeReadOnly {
			writeProblem(w, problem("forbidden", http.StatusForbidden, "read-only token cannot upload"))
			return
		}

		body := http.MaxBytesReader(w, r.Body, maxSize)
		content, err := io.ReadAll(body)
		if err != nil {
			writeProblem(w, problem("requestTooLarge", http.StatusRequestEntityTooLarge, err.Error()))
			return
		}

		contentType := r.Header.Get("Content-Type")
		if contentType == "" {
			contentType = "application/octet-stream"
		} else if mt, _, err := mime.ParseMediaType(contentType); err == nil {
			contentType = mt
		}

		blobID, err := s.Blobs.Upload(r.Context(), accountID, content, contentType)
		if err != nil {
			writeProblem(w, problem("serverFail", http.StatusInternalServerError, err.Error()))
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(uploadResponse{
			AccountID: accountID,
			BlobID:    blobID,
			Type:      contentType,
			Size:      len(content),
		})
	})
}

// DownloadHandler implements GET /download/{accountId}/{blobId}/{name}.
func (s *Server) DownloadHandler() http.HandlerFunc {
	return s.requireAuth(func(w http.ResponseWriter, r *http.Request, username string) {
		accountID := r.PathValue("accountId")
		if accountID != username {
			writeProblem(w, problem("notFound", http.StatusNotFound, "no such account"))
			return
		}
		blobID := r.PathValue("blobId")

		content, contentType, found, err := s.Blobs.Download(r.Context(), accountID, blobID)
		if err != nil {
			writeProblem(w, problem("serverFail", http.StatusInternalServerError, err.Error()))
			return
		}
		if !found {
			writeProblem(w, problem("blobNotFound", http.StatusNotFound, "no such blob"))
			return
		}

		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Length", strconv.Itoa(len(content)))
		w.Write(content)
	})
}
