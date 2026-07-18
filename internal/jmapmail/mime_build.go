package jmapmail

import (
	"bytes"
	"fmt"
	"net/mail"
	"time"

	gomail "github.com/emersion/go-message/mail"
)

// emailCreate is the subset of RFC 8621 §4.1's Email object that Email/set
// create accepts. Attachments and raw per-header access are not supported
// in v1 - see the package doc and README.md's Milestone 2 notes.
type emailCreate struct {
	MailboxIDs map[string]bool           `json:"mailboxIds"`
	Keywords   map[string]bool           `json:"keywords"`
	Subject    string                    `json:"subject"`
	From       []EmailAddress            `json:"from"`
	To         []EmailAddress            `json:"to"`
	CC         []EmailAddress            `json:"cc"`
	BCC        []EmailAddress            `json:"bcc"`
	ReplyTo    []EmailAddress            `json:"replyTo"`
	TextBody   []EmailBodyPart           `json:"textBody"`
	HTMLBody   []EmailBodyPart           `json:"htmlBody"`
	BodyValues map[string]EmailBodyValue `json:"bodyValues"`
}

func toNetAddresses(addrs []EmailAddress) []*mail.Address {
	if len(addrs) == 0 {
		return nil
	}
	out := make([]*mail.Address, len(addrs))
	for i, a := range addrs {
		name := ""
		if a.Name != nil {
			name = *a.Name
		}
		out[i] = &mail.Address{Name: name, Address: a.Email}
	}
	return out
}

// buildMIME renders c as an RFC 5322 message ready for IMAP APPEND.
func buildMIME(c emailCreate) ([]byte, error) {
	if len(c.From) == 0 {
		return nil, fmt.Errorf("from must have at least one address")
	}

	header := gomail.Header{}
	header.SetAddressList("From", toNetAddresses(c.From))
	if len(c.To) > 0 {
		header.SetAddressList("To", toNetAddresses(c.To))
	}
	if len(c.CC) > 0 {
		header.SetAddressList("Cc", toNetAddresses(c.CC))
	}
	if len(c.BCC) > 0 {
		header.SetAddressList("Bcc", toNetAddresses(c.BCC))
	}
	if len(c.ReplyTo) > 0 {
		header.SetAddressList("Reply-To", toNetAddresses(c.ReplyTo))
	}
	header.SetSubject(c.Subject)
	header.SetDate(time.Now())
	if err := header.GenerateMessageID(); err != nil {
		return nil, fmt.Errorf("generate Message-ID: %w", err)
	}

	text, hasText := bodyPartValue(c.TextBody, c.BodyValues)
	html, hasHTML := bodyPartValue(c.HTMLBody, c.BodyValues)
	if !hasText && !hasHTML {
		return nil, fmt.Errorf("textBody or htmlBody (with a matching bodyValues entry) is required")
	}

	var buf bytes.Buffer
	w, err := gomail.CreateWriter(&buf, header)
	if err != nil {
		return nil, fmt.Errorf("create message writer: %w", err)
	}

	switch {
	case hasText && hasHTML:
		iw, err := w.CreateInline()
		if err != nil {
			return nil, err
		}
		if err := writeInlinePart(iw, "text/plain", text); err != nil {
			return nil, err
		}
		if err := writeInlinePart(iw, "text/html", html); err != nil {
			return nil, err
		}
		if err := iw.Close(); err != nil {
			return nil, err
		}
	case hasHTML:
		if err := writeSingleInline(w, "text/html", html); err != nil {
			return nil, err
		}
	default:
		if err := writeSingleInline(w, "text/plain", text); err != nil {
			return nil, err
		}
	}

	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func bodyPartValue(parts []EmailBodyPart, values map[string]EmailBodyValue) (string, bool) {
	if len(parts) == 0 {
		return "", false
	}
	v, ok := values[parts[0].PartID]
	if !ok {
		return "", false
	}
	return v.Value, true
}

func writeInlinePart(iw *gomail.InlineWriter, contentType, content string) error {
	h := gomail.InlineHeader{}
	h.Set("Content-Type", contentType+"; charset=utf-8")
	pw, err := iw.CreatePart(h)
	if err != nil {
		return err
	}
	if _, err := pw.Write([]byte(content)); err != nil {
		pw.Close()
		return err
	}
	return pw.Close()
}

func writeSingleInline(w *gomail.Writer, contentType, content string) error {
	h := gomail.InlineHeader{}
	h.Set("Content-Type", contentType+"; charset=utf-8")
	pw, err := w.CreateSingleInline(h)
	if err != nil {
		return err
	}
	if _, err := pw.Write([]byte(content)); err != nil {
		pw.Close()
		return err
	}
	return pw.Close()
}
