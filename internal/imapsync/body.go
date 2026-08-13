package imapsync

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"mime/quotedprintable"
	"strings"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-message/charset"
)

// TextParts is the decoded plain-text and HTML content of a message,
// picked from the first text/plain and text/html leaf parts in its body
// structure (RFC 8621 §4.1.4's "textBody"/"htmlBody" convention), plus
// whether any part looks like a user-facing attachment.
type TextParts struct {
	Text          string
	HTML          string
	HasAttachment bool
	BodyStructure imap.BodyStructure
}

// leafPart is one text/plain or text/html part found while walking a body
// structure, along with the IMAP part path needed to fetch it.
type leafPart struct {
	path      []int
	mediaType string
	sp        *imap.BodyStructureSinglePart
}

// planBody walks bs and classifies each leaf part: the first inline
// text/plain and text/html parts (for textBody/htmlBody), and whether any
// part is an attachment (has a Content-Disposition: attachment, or is a
// non-text/non-multipart part outside the primary alternative).
func planBody(bs imap.BodyStructure) (textPart, htmlPart *leafPart, hasAttachment bool) {
	bs.Walk(func(path []int, part imap.BodyStructure) bool {
		sp, ok := part.(*imap.BodyStructureSinglePart)
		if !ok {
			return true // descend into multipart containers
		}

		mediaType := strings.ToLower(sp.MediaType())
		disp := sp.Disposition()
		isAttachment := disp != nil && strings.EqualFold(disp.Value, "attachment")

		switch {
		case mediaType == "text/plain" && !isAttachment && textPart == nil:
			textPart = &leafPart{path: path, mediaType: mediaType, sp: sp}
		case mediaType == "text/html" && !isAttachment && htmlPart == nil:
			htmlPart = &leafPart{path: path, mediaType: mediaType, sp: sp}
		case isAttachment:
			hasAttachment = true
		case !strings.HasPrefix(mediaType, "text/") && !strings.HasPrefix(mediaType, "multipart/"):
			// A non-text, non-multipart part with no explicit disposition
			// (e.g. an inline image) still reads as an attachment to a
			// JMAP client.
			hasAttachment = true
		}
		return true
	})
	return textPart, htmlPart, hasAttachment
}

// HasAttachment reports whether bs contains an attachment-shaped part,
// without fetching any body content - cheap enough to use as an
// Email/query filter predicate.
func HasAttachment(bs imap.BodyStructure) bool {
	if bs == nil {
		return false
	}
	_, _, has := planBody(bs)
	return has
}

// fetchBodyStructure fetches just BODYSTRUCTURE for one message.
func (c *Conn) fetchBodyStructure(mailboxName string, uid uint32) (imap.BodyStructure, error) {
	if err := c.selectReadOnly(mailboxName); err != nil {
		return nil, err
	}
	set := imap.UIDSetNum(imap.UID(uid))
	buffers, err := c.client.Fetch(set, &imap.FetchOptions{
		BodyStructure: &imap.FetchItemBodyStructure{},
	}).Collect()
	if err != nil {
		return nil, err
	}
	if len(buffers) == 0 || buffers[0].BodyStructure == nil {
		return nil, fmt.Errorf("message %s uid %d: no BODYSTRUCTURE returned", mailboxName, uid)
	}
	return buffers[0].BodyStructure, nil
}

// FetchTextParts fetches and decodes the text/plain and text/html bodies
// of one message. bs may be nil (e.g. a message served from the
// mailbox_sync cache, which doesn't store BodyStructure - see
// internal/store/email_cache.go) - in that case BODYSTRUCTURE is fetched
// fresh first.
func (c *Conn) FetchTextParts(mailboxName string, uid uint32, bs imap.BodyStructure) (TextParts, error) {
	if bs == nil {
		fetched, err := c.fetchBodyStructure(mailboxName, uid)
		if err != nil {
			return TextParts{}, err
		}
		bs = fetched
	}
	textPart, htmlPart, hasAttachment := planBody(bs)
	result := TextParts{HasAttachment: hasAttachment, BodyStructure: bs}
	if textPart == nil && htmlPart == nil {
		return result, nil
	}

	if err := c.selectReadOnly(mailboxName); err != nil {
		return result, err
	}

	var sections []*imap.FetchItemBodySection
	if textPart != nil {
		sections = append(sections, &imap.FetchItemBodySection{Part: textPart.path, Peek: true})
	}
	if htmlPart != nil {
		sections = append(sections, &imap.FetchItemBodySection{Part: htmlPart.path, Peek: true})
	}

	set := imap.UIDSetNum(imap.UID(uid))
	buffers, err := c.client.Fetch(set, &imap.FetchOptions{BodySection: sections}).Collect()
	if err != nil {
		return result, err
	}
	if len(buffers) == 0 {
		return result, nil
	}
	buf := buffers[0]

	if textPart != nil {
		raw := buf.FindBodySection(&imap.FetchItemBodySection{Part: textPart.path, Peek: true})
		result.Text, err = decodeBodyPart(raw, textPart.sp)
		if err != nil {
			return result, err
		}
	}
	if htmlPart != nil {
		raw := buf.FindBodySection(&imap.FetchItemBodySection{Part: htmlPart.path, Peek: true})
		result.HTML, err = decodeBodyPart(raw, htmlPart.sp)
		if err != nil {
			return result, err
		}
	}
	return result, nil
}

// decodeBodyPart reverses Content-Transfer-Encoding and charset to produce
// UTF-8 text.
func decodeBodyPart(raw []byte, sp *imap.BodyStructureSinglePart) (string, error) {
	var r io.Reader = bytes.NewReader(raw)

	switch strings.ToLower(sp.Encoding) {
	case "base64":
		r = base64.NewDecoder(base64.StdEncoding, r)
	case "quoted-printable":
		r = quotedprintable.NewReader(r)
	case "", "7bit", "8bit", "binary":
		// no transfer decoding needed
	}

	cs := sp.Params["charset"]
	if cs != "" && !strings.EqualFold(cs, "utf-8") && !strings.EqualFold(cs, "us-ascii") {
		decoded, err := charset.Reader(cs, r)
		if err == nil {
			r = decoded
		}
	}

	decoded, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	return string(decoded), nil
}
