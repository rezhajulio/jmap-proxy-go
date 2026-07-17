package difftest

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LoadCases reads every *.json file under root (recursively) as a Case.
// Case files under a path segment named "mutating" are excluded unless
// includeMutating is set, per README.md's mutating/send-test safety rules:
// mutating cases only run behind an explicit flag.
func LoadCases(root string, includeMutating bool) ([]Case, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}

	var paths []string
	if !info.IsDir() {
		paths = []string{root}
	} else {
		err := filepath.Walk(root, func(path string, fi os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if fi.IsDir() || !strings.HasSuffix(path, ".json") {
				return nil
			}
			if !includeMutating && isMutatingPath(path) {
				return nil
			}
			paths = append(paths, path)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(paths)

	cases := make([]Case, 0, len(paths))
	for _, p := range paths {
		body, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("read case %s: %w", p, err)
		}
		cases = append(cases, Case{Path: p, Body: body})
	}
	return cases, nil
}

func isMutatingPath(path string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(path), "/") {
		if seg == "mutating" {
			return true
		}
	}
	return false
}
