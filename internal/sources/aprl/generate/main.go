// Command generate makes the library the azure_aprl source carries from a
// checkout of the Azure Proactive Resiliency Library v2 at one commit:
// every active recommendation on an Azure resource type that has a Resource
// Graph query, and that Advisor does not already judge. Run it through
// make aprl, which fetches the commit and lets git verify every object.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/orchard-suite/trellis/internal/sources/aprl"
)

var (
	guidRE   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// entry is one recommendation as the library's recommendations.yaml
// writes it.
type entry struct {
	Description    string  `yaml:"description"`
	GUID           string  `yaml:"aprlGuid"`
	TypeID         *string `yaml:"recommendationTypeId"`
	Control        string  `yaml:"recommendationControl"`
	Impact         string  `yaml:"recommendationImpact"`
	ResourceType   string  `yaml:"recommendationResourceType"`
	State          string  `yaml:"recommendationMetadataState"`
	Long           string  `yaml:"longDescription"`
	Benefits       string  `yaml:"potentialBenefits"`
	LearnMoreLinks []struct {
		URL string `yaml:"url"`
	} `yaml:"learnMoreLink"`
}

func main() {
	checkout := flag.String("checkout", "", "the library's checkout")
	commit := flag.String("commit", "", "the commit the checkout must be at")
	out := flag.String("out", "", "the library file to write")
	flag.Parse()
	if err := run(*checkout, *commit, *out); err != nil {
		fmt.Fprintln(os.Stderr, "generate:", err)
		os.Exit(1)
	}
}

func run(checkout, commit, out string) error {
	if !commitRE.MatchString(commit) {
		return fmt.Errorf("commit %q is not a full commit id", commit)
	}
	head, err := git(checkout, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if head != commit {
		return fmt.Errorf("the checkout is at %s, not %s", head, commit)
	}
	if dirty, err := git(checkout, "status", "--porcelain"); err != nil || dirty != "" {
		return fmt.Errorf("the checkout is not clean: %v %s", err, dirty)
	}
	lib := aprl.Library{Upstream: aprl.Upstream, Commit: commit, License: "MIT"}
	root := filepath.Join(checkout, "azure-resources")
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "recommendations.yaml" {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var entries []entry
		if err := yaml.Unmarshal(data, &entries); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		for _, e := range entries {
			r, ok, err := recommendation(filepath.Dir(path), e)
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			if ok {
				lib.Recommendations = append(lib.Recommendations, r)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if len(lib.Recommendations) == 0 {
		return errors.New("the checkout holds no recommendation with a query")
	}
	sort.Slice(lib.Recommendations, func(i, j int) bool { return lib.Recommendations[i].GUID < lib.Recommendations[j].GUID })
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(lib); err != nil {
		return err
	}
	if _, err := aprl.Parse(buf.Bytes()); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "%d recommendations at %s\n", len(lib.Recommendations), commit)
	return os.WriteFile(out, buf.Bytes(), 0o644)
}

// recommendation reads one entry's query, and says whether it is one the
// source runs: active, on an Azure resource type, with a query Resource
// Graph can run, and not one Advisor judges.
func recommendation(dir string, e entry) (aprl.Recommendation, bool, error) {
	if !guidRE.MatchString(e.GUID) {
		return aprl.Recommendation{}, false, fmt.Errorf("aprlGuid %q is not a GUID", e.GUID)
	}
	if e.State != "Active" || (e.TypeID != nil && *e.TypeID != "") || !strings.HasPrefix(e.ResourceType, "Microsoft.") {
		return aprl.Recommendation{}, false, nil
	}
	data, err := os.ReadFile(filepath.Join(dir, "kql", e.GUID+".kql"))
	if errors.Is(err, fs.ErrNotExist) {
		return aprl.Recommendation{}, false, nil
	}
	if err != nil {
		return aprl.Recommendation{}, false, err
	}
	query := strings.TrimSpace(string(data))
	if strings.Contains(query, "under-development") || strings.Contains(query, "cannot-be-validated-with-arg") || !hasCode(query) {
		return aprl.Recommendation{}, false, nil
	}
	link := ""
	if len(e.LearnMoreLinks) > 0 {
		link = e.LearnMoreLinks[0].URL
	}
	return aprl.Recommendation{
		GUID: e.GUID, Title: strings.TrimSpace(e.Description), About: strings.TrimSpace(e.Long),
		Benefits: strings.TrimSpace(e.Benefits), Control: e.Control, Impact: e.Impact,
		Type: strings.ToLower(e.ResourceType), Link: link, Query: query,
	}, true, nil
}

// hasCode says whether a query holds a line that is not a comment.
func hasCode(query string) bool {
	for _, line := range strings.Split(query, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "//") {
			return true
		}
	}
	return false
}

func git(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}
