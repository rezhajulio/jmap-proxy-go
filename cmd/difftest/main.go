// Command difftest is the Layer 2 differential-testing harness: it fires
// each JMAP case file at a reference and a candidate server and reports any
// structural difference after normalization. See README.md.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/monperrus/jmap-proxy-go/internal/difftest"
)

func main() {
	referenceURL := flag.String("reference", "", "reference server base URL (required)")
	candidateURL := flag.String("candidate", "", "candidate server base URL (required)")
	account := flag.String("account", "", "JMAP username (required)")
	password := flag.String("password", "", "password (prefer -password-cmd; never pass secrets on the command line in shared shells)")
	passwordCmd := flag.String("password-cmd", "", "shell command whose stdout is the password")
	mutate := flag.Bool("mutate", false, "also run case files under a \"mutating\" directory")
	flag.Parse()

	if *referenceURL == "" || *candidateURL == "" || *account == "" {
		fmt.Fprintln(os.Stderr, "usage: difftest -reference URL -candidate URL -account EMAIL [-password-cmd CMD] CASE_FILE_OR_DIR...")
		os.Exit(2)
	}
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "no case files or directories given")
		os.Exit(2)
	}

	pw := *password
	if *passwordCmd != "" {
		out, err := exec.Command("sh", "-c", *passwordCmd).Output()
		if err != nil {
			fmt.Fprintf(os.Stderr, "password-cmd failed: %v\n", err)
			os.Exit(1)
		}
		pw = strings.TrimSpace(string(out))
	}
	if pw == "" {
		fmt.Fprintln(os.Stderr, "no password: pass -password or -password-cmd")
		os.Exit(2)
	}

	reference := difftest.NewClient(*referenceURL, *account, pw)
	candidate := difftest.NewClient(*candidateURL, *account, pw)

	var allCases []difftest.Case
	for _, target := range flag.Args() {
		cases, err := difftest.LoadCases(target, *mutate)
		if err != nil {
			fmt.Fprintf(os.Stderr, "load cases from %s: %v\n", target, err)
			os.Exit(1)
		}
		allCases = append(allCases, cases...)
	}
	if len(allCases) == 0 {
		fmt.Fprintln(os.Stderr, "no case files matched")
		os.Exit(1)
	}

	failed := 0
	for _, c := range allCases {
		result := difftest.Run(reference, candidate, c)
		if result.Passed() {
			fmt.Printf("PASS  %s\n", c.Path)
			continue
		}
		failed++
		fmt.Printf("FAIL  %s\n", c.Path)
		if result.RefErr != nil {
			fmt.Printf("      %v\n", result.RefErr)
		}
		if result.CandErr != nil {
			fmt.Printf("      %v\n", result.CandErr)
		}
		for _, d := range result.Differences {
			fmt.Printf("      %s\n", d)
		}
	}

	fmt.Printf("\n%d/%d cases passed\n", len(allCases)-failed, len(allCases))
	if failed > 0 {
		os.Exit(1)
	}
}
