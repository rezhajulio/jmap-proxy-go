package jmapmail

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-imap/v2"
	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
)

// EmailAddress is the RFC 8621 §4.1.2.3 EmailAddress object.
type EmailAddress struct {
	Name  *string `json:"name"`
	Email string  `json:"email"`
}

// EmailBodyValue is the RFC 8621 §4.1.4 EmailBodyValue object.
type EmailBodyValue struct {
	Value             string `json:"value"`
	IsEncodingProblem bool   `json:"isEncodingProblem"`
	IsTruncated       bool   `json:"isTruncated"`
}

// EmailBodyPart is a (simplified) RFC 8621 §4.1.4 EmailBodyPart object, as
// used in textBody/htmlBody.
type EmailBodyPart struct {
	PartID string `json:"partId"`
	Type   string `json:"type"`
	Size   int    `json:"size"`
}

// Email is the RFC 8621 §4.1 Email object (core-property subset - v1 does
// not yet expose bodyStructure/attachments/header:* per-header access).
type Email struct {
	ID            string                    `json:"id"`
	BlobID        string                    `json:"blobId"`
	ThreadID      string                    `json:"threadId"`
	MailboxIDs    map[string]bool           `json:"mailboxIds"`
	Keywords      map[string]bool           `json:"keywords"`
	Size          uint32                    `json:"size"`
	ReceivedAt    string                    `json:"receivedAt"`
	MessageID     []string                  `json:"messageId,omitempty"`
	InReplyTo     []string                  `json:"inReplyTo,omitempty"`
	SentAt        *string                   `json:"sentAt"`
	Subject       *string                   `json:"subject"`
	From          []EmailAddress            `json:"from,omitempty"`
	To            []EmailAddress            `json:"to,omitempty"`
	CC            []EmailAddress            `json:"cc,omitempty"`
	BCC           []EmailAddress            `json:"bcc,omitempty"`
	ReplyTo       []EmailAddress            `json:"replyTo,omitempty"`
	HasAttachment bool                      `json:"hasAttachment"`
	Preview       string                    `json:"preview"`
	BodyValues    map[string]EmailBodyValue `json:"bodyValues,omitempty"`
	TextBody      []EmailBodyPart           `json:"textBody,omitempty"`
	HTMLBody      []EmailBodyPart           `json:"htmlBody,omitempty"`
}

const previewMaxLen = 256

// encodeEmailID identifies a message by the (mailbox, UID) IMAP address it
// was fetched at. See internal/jmapmail package doc: v1 does not deduplicate
// a message across multiple mailboxes, so each IMAP copy is its own Email.
func encodeEmailID(mailboxName string, uid uint32) string {
	return encodeID(mailboxName + "\x00" + strconv.FormatUint(uint64(uid), 10))
}

func decodeEmailID(id string) (mailboxName string, uid uint32, err error) {
	decoded, err := decodeID(id)
	if err != nil {
		return "", 0, err
	}
	idx := strings.LastIndexByte(decoded, 0)
	if idx < 0 {
		return "", 0, fmt.Errorf("malformed Email id %q", id)
	}
	n, err := strconv.ParseUint(decoded[idx+1:], 10, 32)
	if err != nil {
		return "", 0, fmt.Errorf("malformed Email id %q: %w", id, err)
	}
	return decoded[:idx], uint32(n), nil
}

func keywordsFromFlags(flags []imap.Flag) map[string]bool {
	kw := map[string]bool{}
	for _, f := range flags {
		switch f {
		case imap.FlagSeen:
			kw["$seen"] = true
		case imap.FlagAnswered:
			kw["$answered"] = true
		case imap.FlagFlagged:
			kw["$flagged"] = true
		case imap.FlagDraft:
			kw["$draft"] = true
		case imap.FlagDeleted:
			kw["$deleted"] = true
		case imap.FlagForwarded:
			kw["$forwarded"] = true
		default:
			s := string(f)
			if !strings.HasPrefix(s, "\\") {
				// RFC 8621 §4.1.3: non-"$"-prefixed IMAP keywords are
				// case-insensitive and MUST be lowercased when converted
				// to a JMAP keyword.
				kw[strings.ToLower(s)] = true
			}
		}
	}
	return kw
}

func addressesFromIMAP(addrs []imap.Address) []EmailAddress {
	if len(addrs) == 0 {
		return nil
	}
	out := make([]EmailAddress, len(addrs))
	for i, a := range addrs {
		out[i] = EmailAddress{Email: a.Mailbox + "@" + a.Host}
		if a.Name != "" {
			name := a.Name
			out[i].Name = &name
		}
	}
	return out
}

var htmlTagRe = regexp.MustCompile(`<[^>]*>`)

// stripHTMLTags produces a plain-text approximation of an HTML body for use
// as a preview - RFC 8621 §4.1.4's "preview" is plain text, so a raw
// text/html body must never be shown with its markup intact.
func stripHTMLTags(s string) string {
	return html.UnescapeString(htmlTagRe.ReplaceAllString(s, " "))
}

func truncatePreview(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= previewMaxLen {
		return s
	}
	// Truncate on a rune boundary.
	b := []byte(s)[:previewMaxLen]
	for len(b) > 0 && !utf8.RuneStart(b[len(b)-1]) {
		b = b[:len(b)-1]
	}
	return string(b) + "…"
}

// fromIMAPEmail converts a fetched IMAP message into a JMAP Email. text is
// only populated when the caller fetched body content (Email/get); a nil
// text means textBody/htmlBody/bodyValues/preview are omitted, matching
// callers (e.g. Email/query) that only need metadata.
func fromIMAPEmail(r *idResolver, msg imapsync.Email, threadID string, text *imapsync.TextParts) Email {
	e := Email{
		ID:         encodeEmailID(msg.MailboxName, msg.UID),
		BlobID:     encodeEmailID(msg.MailboxName, msg.UID),
		ThreadID:   threadID,
		MailboxIDs: map[string]bool{r.mailboxID(msg.MailboxName): true},
		Keywords:   keywordsFromFlags(msg.Flags),
		Size:       msg.Size,
		ReceivedAt: msg.InternalDate.UTC().Format(time.RFC3339),
	}

	if env := msg.Envelope; env != nil {
		if env.Subject != "" {
			s := env.Subject
			e.Subject = &s
		}
		if !env.Date.IsZero() {
			s := env.Date.UTC().Format(time.RFC3339)
			e.SentAt = &s
		}
		if env.MessageID != "" {
			e.MessageID = []string{env.MessageID}
		}
		if len(env.InReplyTo) > 0 {
			e.InReplyTo = env.InReplyTo
		}
		e.From = addressesFromIMAP(env.From)
		e.To = addressesFromIMAP(env.To)
		e.CC = addressesFromIMAP(env.Cc)
		e.BCC = addressesFromIMAP(env.Bcc)
		e.ReplyTo = addressesFromIMAP(env.ReplyTo)
	}

	if text != nil {
		e.HasAttachment = text.HasAttachment
		e.BodyValues = map[string]EmailBodyValue{}
		if text.Text != "" {
			e.TextBody = []EmailBodyPart{{PartID: "text", Type: "text/plain", Size: len(text.Text)}}
			e.BodyValues["text"] = EmailBodyValue{Value: text.Text}
			e.Preview = truncatePreview(text.Text)
		}
		if text.HTML != "" {
			e.HTMLBody = []EmailBodyPart{{PartID: "html", Type: "text/html", Size: len(text.HTML)}}
			e.BodyValues["html"] = EmailBodyValue{Value: text.HTML}
			if e.Preview == "" {
				e.Preview = truncatePreview(stripHTMLTags(text.HTML))
			}
		}
	}

	return e
}
