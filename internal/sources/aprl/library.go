package aprl

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Upstream is where the library comes from.
const Upstream = "https://github.com/Azure/Azure-Proactive-Resiliency-Library-v2"

// Library is the Azure Proactive Resiliency Library v2 at one commit, as
// the source carries it: library.json, which make aprl writes. The
// library is Microsoft's, under the MIT license.
type Library struct {
	Upstream string `json:"upstream"`
	// Commit is the library's commit it was made from. The library
	// publishes no tags, so a commit is the version.
	Commit          string           `json:"commit"`
	License         string           `json:"license"`
	Recommendations []Recommendation `json:"recommendations"`
}

// Recommendation is one of the library's recommendations, with the
// Resource Graph query that returns each resource that does not meet it.
type Recommendation struct {
	GUID     string `json:"guid"`
	Title    string `json:"title"`
	About    string `json:"about"`
	Benefits string `json:"benefits"`
	// Control is the library's category, such as HighAvailability.
	Control string `json:"control"`
	// Impact is High, Medium, or Low.
	Impact string `json:"impact"`
	// Type is the Azure resource type it judges, lower case.
	Type  string `json:"type"`
	Link  string `json:"link"`
	Query string `json:"query"`
}

//go:embed library.json
var library []byte

var commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Parse reads a library and checks it.
func Parse(data []byte) (Library, error) {
	var lib Library
	if err := json.Unmarshal(data, &lib); err != nil {
		return lib, fmt.Errorf("aprl library: %w", err)
	}
	if !commitRE.MatchString(lib.Commit) {
		return lib, fmt.Errorf("aprl library: commit %q is not a full commit id", lib.Commit)
	}
	seen := map[string]bool{}
	for _, r := range lib.Recommendations {
		if r.GUID == "" || r.Title == "" || r.Type == "" || strings.TrimSpace(r.Query) == "" {
			return lib, fmt.Errorf("aprl library: recommendation %q lacks a guid, a title, a type, or a query", r.GUID)
		}
		if seen[r.GUID] {
			return lib, fmt.Errorf("aprl library: recommendation %s is there twice", r.GUID)
		}
		seen[r.GUID] = true
	}
	return lib, nil
}

// Carried is the library the source carries.
func Carried() (Library, error) { return Parse(library) }
