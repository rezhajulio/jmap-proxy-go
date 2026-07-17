// Package difftest_integration wires the Layer 2 differential-testing
// harness (internal/difftest) into `go test ./...`, per README.md. It is
// opt-in: without JMAP_DIFFTEST_REFERENCE and JMAP_DIFFTEST_CANDIDATE set,
// every test here is skipped rather than failed, so `go test ./...` stays
// green in environments with no live backend (plain CI, a fresh checkout).
package difftest_integration

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/monperrus/jmap-proxy-go/internal/difftest"
)

func resolvePassword(t *testing.T) string {
	t.Helper()
	if pw := os.Getenv("JMAP_DIFFTEST_PASSWORD"); pw != "" {
		return pw
	}
	if cmd := os.Getenv("JMAP_DIFFTEST_PASSWORD_CMD"); cmd != "" {
		out, err := exec.Command("sh", "-c", cmd).Output()
		if err != nil {
			t.Fatalf("JMAP_DIFFTEST_PASSWORD_CMD failed: %v", err)
		}
		return strings.TrimSpace(string(out))
	}
	t.Fatal("neither JMAP_DIFFTEST_PASSWORD nor JMAP_DIFFTEST_PASSWORD_CMD is set")
	return ""
}

func TestDifferentialCases(t *testing.T) {
	referenceURL := os.Getenv("JMAP_DIFFTEST_REFERENCE")
	candidateURL := os.Getenv("JMAP_DIFFTEST_CANDIDATE")
	if referenceURL == "" || candidateURL == "" {
		t.Skip("JMAP_DIFFTEST_REFERENCE / JMAP_DIFFTEST_CANDIDATE not set; skipping live differential tests")
	}
	account := os.Getenv("JMAP_DIFFTEST_ACCOUNT")
	if account == "" {
		t.Fatal("JMAP_DIFFTEST_ACCOUNT is required when JMAP_DIFFTEST_REFERENCE/CANDIDATE are set")
	}
	password := resolvePassword(t)
	runMutating := os.Getenv("JMAP_RUN_MUTATING") == "1"

	reference := difftest.NewClient(referenceURL, account, password)
	candidate := difftest.NewClient(candidateURL, account, password)

	cases, err := difftest.LoadCases("cases", runMutating)
	if err != nil {
		t.Fatalf("load cases: %v", err)
	}
	if len(cases) == 0 {
		t.Skip("no case files under difftest/cases")
	}

	for _, c := range cases {
		c := c
		t.Run(c.Path, func(t *testing.T) {
			result := difftest.Run(reference, candidate, c)
			if result.RefErr != nil {
				t.Fatalf("reference server: %v", result.RefErr)
			}
			if result.CandErr != nil {
				t.Fatalf("candidate server: %v", result.CandErr)
			}
			for _, d := range result.Differences {
				t.Errorf("%s", d)
			}
		})
	}
}
