package jmapmail

import "github.com/emersion/go-imap/v2"

// jmapToIMAPFlag reverses keywordsFromFlags for the well-known JMAP
// keywords (RFC 8621 §4.1.3); anything else is passed through as a raw
// (already-lowercased, per keywordsFromFlags) IMAP keyword.
var jmapToIMAPFlag = map[string]imap.Flag{
	"$seen":      imap.FlagSeen,
	"$answered":  imap.FlagAnswered,
	"$flagged":   imap.FlagFlagged,
	"$draft":     imap.FlagDraft,
	"$deleted":   imap.FlagDeleted,
	"$forwarded": imap.FlagForwarded,
}

// keywordsToFlags converts a JMAP keywords set (only the true-valued
// entries) into the IMAP flags to apply.
func keywordsToFlags(keywords map[string]bool) []imap.Flag {
	var flags []imap.Flag
	for kw, set := range keywords {
		if !set {
			continue
		}
		if f, ok := jmapToIMAPFlag[kw]; ok {
			flags = append(flags, f)
		} else {
			flags = append(flags, imap.Flag(kw))
		}
	}
	return flags
}

func keywordToFlag(keyword string) imap.Flag {
	if f, ok := jmapToIMAPFlag[keyword]; ok {
		return f
	}
	return imap.Flag(keyword)
}
