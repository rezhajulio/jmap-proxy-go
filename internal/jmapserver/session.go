// Package jmapserver implements the RFC 8620 JMAP Core transport: the
// session object, POST /jmap method-call dispatch with result references,
// and request-level RFC 7807 problem-detail errors.
package jmapserver

// Session is the RFC 8620 §2 Session object.
type Session struct {
	Capabilities    map[string]any     `json:"capabilities"`
	Accounts        map[string]Account `json:"accounts"`
	PrimaryAccounts map[string]string  `json:"primaryAccounts"`
	Username        string             `json:"username"`
	APIURL          string             `json:"apiUrl"`
	DownloadURL     string             `json:"downloadUrl"`
	UploadURL       string             `json:"uploadUrl"`
	EventSourceURL  string             `json:"eventSourceUrl"`
	State           string             `json:"state"`
}

// Account is the RFC 8620 §2 Account object.
type Account struct {
	Name                string         `json:"name"`
	IsPersonal          bool           `json:"isPersonal"`
	IsReadOnly          bool           `json:"isReadOnly"`
	AccountCapabilities map[string]any `json:"accountCapabilities"`
}

const (
	CapCore       = "urn:ietf:params:jmap:core"
	CapMail       = "urn:ietf:params:jmap:mail"
	CapSubmission = "urn:ietf:params:jmap:submission"
	CapQuota      = "urn:ietf:params:jmap:quota"
)

// SubmissionCapability is the value advertised for
// urn:ietf:params:jmap:submission (RFC 8621 §7.1). MaxDelayedSend is 0:
// EmailSubmission/set sends synchronously, no scheduled/delayed sends.
type SubmissionCapability struct {
	MaxDelayedSend       uint64         `json:"maxDelayedSend"`
	SubmissionExtensions map[string]any `json:"submissionExtensions"`
}

// CoreCapability is the value advertised for urn:ietf:params:jmap:core.
type CoreCapability struct {
	MaxSizeUpload         uint64   `json:"maxSizeUpload"`
	MaxConcurrentUpload   uint64   `json:"maxConcurrentUpload"`
	MaxSizeRequest        uint64   `json:"maxSizeRequest"`
	MaxConcurrentRequests uint64   `json:"maxConcurrentRequests"`
	MaxCallsInRequest     uint64   `json:"maxCallsInRequest"`
	MaxObjectsInGet       uint64   `json:"maxObjectsInGet"`
	MaxObjectsInSet       uint64   `json:"maxObjectsInSet"`
	CollationAlgorithms   []string `json:"collationAlgorithms"`
}

// MailCapability is the value advertised in accountCapabilities for
// urn:ietf:params:jmap:mail (RFC 8621 §4.1). MaxMailboxesPerEmail and
// MaxMailboxDepth are nullable per spec (null = no limit); the IMAP backend
// enforces neither, so both stay nil.
type MailCapability struct {
	MaxMailboxesPerEmail       *uint64  `json:"maxMailboxesPerEmail"`
	MaxMailboxDepth            *uint64  `json:"maxMailboxDepth"`
	MaxSizeMailboxName         uint64   `json:"maxSizeMailboxName"`
	MaxSizeAttachmentsPerEmail uint64   `json:"maxSizeAttachmentsPerEmail"`
	EmailQuerySortOptions      []string `json:"emailQuerySortOptions"`
	MayCreateTopLevelMailbox   bool     `json:"mayCreateTopLevelMailbox"`
}

// BuildSession assembles a session object for a single-account (accountId ==
// username) IMAP-backed deployment.
func BuildSession(baseURL, username, state string) Session {
	accountID := username
	return Session{
		Capabilities: map[string]any{
			CapCore: CoreCapability{
				MaxSizeUpload:         50_000_000,
				MaxConcurrentUpload:   4,
				MaxSizeRequest:        10_000_000,
				MaxConcurrentRequests: 4,
				MaxCallsInRequest:     32,
				MaxObjectsInGet:       500,
				MaxObjectsInSet:       500,
				CollationAlgorithms:   []string{"i;unicode-casemap"},
			},
			CapMail: map[string]any{},
			CapSubmission: SubmissionCapability{
				MaxDelayedSend:       0,
				SubmissionExtensions: map[string]any{},
			},
			CapQuota: map[string]any{},
		},
		Accounts: map[string]Account{
			accountID: {
				Name:       username,
				IsPersonal: true,
				IsReadOnly: false,
				AccountCapabilities: map[string]any{
					CapMail: MailCapability{
						MaxMailboxesPerEmail:       nil,
						MaxMailboxDepth:            nil,
						MaxSizeMailboxName:         255,
						MaxSizeAttachmentsPerEmail: 50_000_000,
						EmailQuerySortOptions:      []string{"receivedAt", "size", "subject"},
						MayCreateTopLevelMailbox:   true,
					},
					CapSubmission: map[string]any{},
					CapQuota:      map[string]any{},
				},
			},
		},
		PrimaryAccounts: map[string]string{
			CapMail:       accountID,
			CapSubmission: accountID,
			CapQuota:      accountID,
		},
		Username:       username,
		APIURL:         baseURL + "/jmap",
		DownloadURL:    baseURL + "/download/{accountId}/{blobId}/{name}?type={type}",
		UploadURL:      baseURL + "/upload/{accountId}",
		EventSourceURL: baseURL + "/eventsource?types={types}&closeafter={closeafter}&ping={ping}",
		State:          state,
	}
}
