package imapsync

import "github.com/emersion/go-imap/v2"

// Quota is one (root, resource type) quota entry, e.g. the STORAGE quota
// for the root that owns INBOX.
type Quota struct {
	Root         string
	ResourceType string // RFC 9208 §5, e.g. "STORAGE", "MESSAGE"
	Usage        int64
	Limit        int64
}

// GetQuotaRoots fetches every quota entry covering mailboxName via IMAP
// GETQUOTAROOT (RFC 9208). Returns an empty slice, no error, if the server
// doesn't advertise the QUOTA extension.
func (c *Conn) GetQuotaRoots(mailboxName string) ([]Quota, error) {
	if !c.client.Caps().Has(imap.CapQuota) {
		return nil, nil
	}
	data, err := c.client.GetQuotaRoot(mailboxName).Wait()
	if err != nil {
		return nil, err
	}
	var out []Quota
	for _, qd := range data {
		for resType, resData := range qd.Resources {
			out = append(out, Quota{
				Root:         qd.Root,
				ResourceType: string(resType),
				Usage:        resData.Usage,
				Limit:        resData.Limit,
			})
		}
	}
	return out, nil
}
