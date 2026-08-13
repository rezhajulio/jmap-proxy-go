package imapsync

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"mime/quotedprintable"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
)

// selectReadWrite SELECTs a mailbox for a mutating operation (flag changes,
// expunge). Unlike selectReadOnly, this is allowed to have IMAP-side
// side effects (e.g. a first SELECT sometimes clears \Recent) - JMAP
// mutations are expected to change state, unlike reads.
func (c *Conn) selectReadWrite(mailboxName string) error {
	_, err := c.client.Select(mailboxName, nil).Wait()
	return err
}

// AppendMessage IMAP-APPENDs raw (a full RFC 5322 message) to mailboxName
// with the given flags and internal date, returning the new message's UID.
// UID is only populated when the server supports UIDPLUS or IMAP4rev2;
// callers must treat a zero UID as "unknown, re-fetch to discover it".
func (c *Conn) AppendMessage(mailboxName string, raw []byte, flags []imap.Flag, receivedAt time.Time) (uid uint32, err error) {
	cmd := c.client.Append(mailboxName, int64(len(raw)), &imap.AppendOptions{Flags: flags, Time: receivedAt})
	if _, werr := cmd.Write(raw); werr != nil {
		cmd.Close()
		return 0, fmt.Errorf("append: %w", werr)
	}
	if cerr := cmd.Close(); cerr != nil {
		return 0, fmt.Errorf("append: %w", cerr)
	}
	data, err := cmd.Wait()
	if err != nil {
		return 0, fmt.Errorf("append: %w", err)
	}
	return uint32(data.UID), nil
}

// CopyMessage IMAP-COPYs one message into destMailbox, returning its UID
// there. Like AppendMessage, a zero return means the server didn't report
// UIDPLUS/IMAP4rev2 COPYUID data.
func (c *Conn) CopyMessage(srcMailbox string, uid uint32, destMailbox string) (destUID uint32, err error) {
	if err := c.selectReadWrite(srcMailbox); err != nil {
		return 0, err
	}
	data, err := c.client.Copy(imap.UIDSetNum(imap.UID(uid)), destMailbox).Wait()
	if err != nil {
		return 0, fmt.Errorf("copy: %w", err)
	}
	if dest, ok := data.DestUIDs.Nums(); ok && len(dest) == 1 {
		return uint32(dest[0]), nil
	}
	return 0, nil
}

// SetFlags applies a STORE command for one message's flags.
func (c *Conn) SetFlags(mailboxName string, uid uint32, op imap.StoreFlagsOp, flags []imap.Flag) error {
	if err := c.selectReadWrite(mailboxName); err != nil {
		return err
	}
	_, err := c.client.Store(imap.UIDSetNum(imap.UID(uid)), &imap.StoreFlags{Op: op, Silent: true, Flags: flags}, nil).Collect()
	return err
}

// ExpungeMessage marks one message \Deleted and expunges it. It prefers
// UID EXPUNGE (RFC 4315 UIDPLUS), which only removes the target message;
// without UIDPLUS it falls back to a plain EXPUNGE, which removes every
// \Deleted message in the mailbox (a real risk if the account has other
// stray \Deleted messages awaiting expunge - acceptable for v1 given the
// target deployment's Dovecot backend supports UIDPLUS).
func (c *Conn) ExpungeMessage(mailboxName string, uid uint32) error {
	if err := c.SetFlags(mailboxName, uid, imap.StoreFlagsAdd, []imap.Flag{imap.FlagDeleted}); err != nil {
		return fmt.Errorf("mark \\Deleted: %w", err)
	}
	if c.client.Caps().Has(imap.CapUIDPlus) {
		_, err := c.client.UIDExpunge(imap.UIDSetNum(imap.UID(uid))).Collect()
		return err
	}
	_, err := c.client.Expunge().Collect()
	return err
}

// FetchRaw fetches the full RFC 5322 content of one message.
func (c *Conn) FetchRaw(mailboxName string, uid uint32) ([]byte, error) {
	if err := c.selectReadOnly(mailboxName); err != nil {
		return nil, err
	}
	set := imap.UIDSetNum(imap.UID(uid))
	buffers, err := c.client.Fetch(set, &imap.FetchOptions{
		BodySection: []*imap.FetchItemBodySection{{Peek: true}},
	}).Collect()
	if err != nil {
		return nil, err
	}
	if len(buffers) == 0 {
		return nil, fmt.Errorf("message %s uid %d not found", mailboxName, uid)
	}
	return buffers[0].FindBodySection(&imap.FetchItemBodySection{Peek: true}), nil
}

// FetchPart fetches the decoded MIME body part designated by a JMAP/IMAP part
// path (for example "1.2"). It reverses Content-Transfer-Encoding as RFC
// 8621 requires for EmailBodyPart blobs; PEEK never marks a message as seen.
func (c *Conn) FetchPart(mailboxName string, uid uint32, partID string) ([]byte, error) {
	path := make([]int, 0, strings.Count(partID, ".")+1)
	for _, component := range strings.Split(partID, ".") {
		n, err := strconv.Atoi(component)
		if err != nil || n < 1 {
			return nil, fmt.Errorf("invalid MIME part id %q", partID)
		}
		path = append(path, n)
	}
	bs, err := c.fetchBodyStructure(mailboxName, uid)
	if err != nil {
		return nil, err
	}
	var encoding string
	found := false
	bs.Walk(func(partPath []int, part imap.BodyStructure) bool {
		if pathPartID(partPath) != partID {
			return true
		}
		if single, ok := part.(*imap.BodyStructureSinglePart); ok {
			encoding = single.Encoding
			found = true
		}
		return false
	})
	if !found {
		return nil, fmt.Errorf("MIME part %q not found", partID)
	}
	if err := c.selectReadOnly(mailboxName); err != nil {
		return nil, err
	}
	section := &imap.FetchItemBodySection{Part: path, Peek: true}
	buffers, err := c.client.Fetch(imap.UIDSetNum(imap.UID(uid)), &imap.FetchOptions{BodySection: []*imap.FetchItemBodySection{section}}).Collect()
	if err != nil {
		return nil, err
	}
	if len(buffers) == 0 {
		return nil, fmt.Errorf("message %s uid %d not found", mailboxName, uid)
	}
	raw := buffers[0].FindBodySection(section)
	return decodeTransfer(raw, encoding)
}

func pathPartID(path []int) string {
	parts := make([]string, len(path))
	for i, n := range path {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ".")
}

func decodeTransfer(raw []byte, encoding string) ([]byte, error) {
	var r io.Reader = bytes.NewReader(raw)
	switch strings.ToLower(encoding) {
	case "base64":
		r = base64.NewDecoder(base64.StdEncoding, r)
	case "quoted-printable":
		r = quotedprintable.NewReader(r)
	}
	return io.ReadAll(r)
}
