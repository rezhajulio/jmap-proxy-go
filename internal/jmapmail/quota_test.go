package jmapmail

import (
	"testing"

	"github.com/monperrus/jmap-proxy-go/internal/imapsync"
)

func TestFromIMAPQuotaStorageScaledToOctets(t *testing.T) {
	q := fromIMAPQuota(imapsync.Quota{Root: "", ResourceType: "STORAGE", Usage: 100, Limit: 1000})
	if q.ResourceType != "octets" {
		t.Fatalf("expected resourceType octets, got %q", q.ResourceType)
	}
	if q.Used != 100*1024 || q.HardLimit != 1000*1024 {
		t.Fatalf("expected usage/limit scaled by 1024, got used=%d hardLimit=%d", q.Used, q.HardLimit)
	}
}

func TestFromIMAPQuotaMessageCount(t *testing.T) {
	q := fromIMAPQuota(imapsync.Quota{Root: "", ResourceType: "MESSAGE", Usage: 5, Limit: 100})
	if q.ResourceType != "count" {
		t.Fatalf("expected resourceType count, got %q", q.ResourceType)
	}
	if q.Used != 5 || q.HardLimit != 100 {
		t.Fatalf("expected unscaled usage/limit for count, got used=%d hardLimit=%d", q.Used, q.HardLimit)
	}
}

func TestFromIMAPQuotaIncludesMailType(t *testing.T) {
	q := fromIMAPQuota(imapsync.Quota{Root: "", ResourceType: "STORAGE"})
	if len(q.Types) != 1 || q.Types[0] != "Mail" {
		t.Fatalf("expected types=[Mail], got %v", q.Types)
	}
}

func TestQuotaSetStateChangesWithUsage(t *testing.T) {
	a := quotaSetState([]imapsync.Quota{{Usage: 100}})
	b := quotaSetState([]imapsync.Quota{{Usage: 200}})
	if a == b {
		t.Fatal("expected state to change when usage changes")
	}
}
