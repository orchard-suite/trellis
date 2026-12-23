// Package standard is the estate's standard as trellis takes it from a
// Vantage hub: the edition of one scope, whose pack pins it installs by
// version and hash and whose lines its verdicts name, the exceptions the
// hub holds, and trellis's own built-in sets, which a new estate is judged
// by until its standard says otherwise.
package standard

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/orchard-suite/trellis/internal/obs"
)

// Client reads one hub's standards and exceptions over its REST API with a
// bearer token.
type Client struct {
	base  string
	token string
	http  *http.Client
}

// NewClient talks to the hub at base, such as https://vantage.example.test.
func NewClient(base, token string) *Client {
	return &Client{base: strings.TrimRight(base, "/"), token: token, http: obs.Client(30 * time.Second)}
}

// Edition is a published edition of one scope's standard.
type Edition struct {
	Scope   string `json:"scope"`
	Version int    `json:"version"`
	Hash    string `json:"hash"`
	Lines   []Line `json:"lines"`
	Packs   []Pin  `json:"packs"`
}

// Ref names the edition as a verdict does: scope@version.
func (e *Edition) Ref() string { return fmt.Sprintf("%s@%d", e.Scope, e.Version) }

// Line is one line of the edition: a record's position.
type Line struct {
	Ref       string   `json:"ref"`
	Title     string   `json:"title"`
	Area      string   `json:"area"`
	Text      string   `json:"text"`
	Binding   string   `json:"binding"`
	CheckedBy []string `json:"checked_by"`
}

// Pin is a pack the edition carries: the pack trellis installs, by id,
// version, and hash, with the parameters the scope set and whether it is
// on. A pin of origin source names a pack a source brings each pass, and
// that source, and has no version, hash, or parameters (TRL-5003).
type Pin struct {
	Pack       string         `json:"pack"`
	Version    string         `json:"version"`
	Hash       string         `json:"hash"`
	Origin     string         `json:"origin"`
	Source     string         `json:"source"`
	Parameters map[string]any `json:"parameters"`
	On         bool           `json:"on"`
	From       string         `json:"from"`
}

// FromSource is the origin of a pin that names a pack a source brings.
const FromSource = "source"

// Exception is an exception the hub holds, as its API lists it.
type Exception struct {
	ID      string `json:"id"`
	Number  int    `json:"number"`
	State   string `json:"state"`
	InForce bool   `json:"inForce"`
	Line    struct {
		Ref       string   `json:"ref"`
		Text      string   `json:"text"`
		CheckedBy []string `json:"checkedBy"`
	} `json:"line"`
	Covers struct {
		Scope   string   `json:"scope"`
		Records []string `json:"records"`
		Things  []string `json:"things"`
	} `json:"covers"`
	// Rules are the entries of the line's checkedBy it bends; none is
	// every rule that checks the line.
	Rules     []string   `json:"rules"`
	Reason    string     `json:"reason"`
	Safeguard string     `json:"safeguard"`
	Ends      string     `json:"ends"`
	GrantedBy string     `json:"grantedBy"`
	Granted   *time.Time `json:"granted"`
}

// edition is the hub's answer for a scope's standard.
type edition struct {
	Edition *struct {
		Scope   string `json:"scope"`
		Version int    `json:"version"`
		State   string `json:"state"`
		Hash    string `json:"hash"`
		Body    struct {
			Lines []struct {
				Ref      string `json:"ref"`
				Title    string `json:"title"`
				Area     string `json:"area"`
				Held     *int   `json:"held"`
				Position struct {
					Line      string   `json:"line"`
					Binding   string   `json:"binding"`
					CheckedBy []string `json:"checked_by"`
				} `json:"position"`
			} `json:"lines"`
			Packs []Pin `json:"packs"`
		} `json:"body"`
	} `json:"edition"`
}

// Edition reads the newest published edition of scope, or nil when the
// scope has none yet.
func (c *Client) Edition(ctx context.Context, scope string) (*Edition, error) {
	var got edition
	if err := c.get(ctx, "/api/v1/standards/"+url.PathEscape(scope), &got); err != nil {
		return nil, err
	}
	if got.Edition == nil {
		return nil, nil
	}
	e := got.Edition
	if e.State != "published" {
		return nil, fmt.Errorf("the hub answered edition %d of %s, which is %s, not published", e.Version, scope, e.State)
	}
	out := &Edition{Scope: scope, Version: e.Version, Hash: e.Hash, Packs: e.Body.Packs}
	for _, l := range e.Body.Lines {
		// A line an open conflict holds back is not in force here.
		if l.Held != nil {
			continue
		}
		out.Lines = append(out.Lines, Line{Ref: l.Ref, Title: l.Title, Area: l.Area, Text: l.Position.Line, Binding: l.Position.Binding, CheckedBy: l.Position.CheckedBy})
	}
	return out, nil
}

// Exceptions reads every exception in force.
func (c *Client) Exceptions(ctx context.Context) ([]Exception, error) {
	var got struct {
		Exceptions []Exception `json:"exceptions"`
	}
	if err := c.get(ctx, "/api/v1/exceptions?inForce=true", &got); err != nil {
		return nil, err
	}
	return got.Exceptions, nil
}

func (c *Client) get(ctx context.Context, path string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(body))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return fmt.Errorf("GET %s: %s: %s", path, res.Status, msg)
	}
	if err := json.Unmarshal(body, into); err != nil {
		return fmt.Errorf("GET %s: %w", path, err)
	}
	return nil
}

// DocumentURL is where a person reads a document, named workspace/doc.
func (c *Client) DocumentURL(doc string) string {
	return c.base + "/w/" + doc
}

// Pages are the paths of the Markdown pages of a document's head
// version, the document named workspace/doc.
func (c *Client) Pages(ctx context.Context, doc string) ([]string, error) {
	ws, name, ok := strings.Cut(doc, "/")
	if !ok {
		return nil, fmt.Errorf("document %q is not workspace/doc", doc)
	}
	var got struct {
		Pages []struct {
			Path string `json:"path"`
		} `json:"pages"`
	}
	if err := c.get(ctx, "/api/v1/workspaces/"+url.PathEscape(ws)+"/documents/"+url.PathEscape(name)+"/pages", &got); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(got.Pages))
	for _, p := range got.Pages {
		out = append(out, p.Path)
	}
	return out, nil
}

// Page is one page of a document's head version, as Markdown text.
func (c *Client) Page(ctx context.Context, doc, path string) (string, error) {
	ws, name, ok := strings.Cut(doc, "/")
	if !ok {
		return "", fmt.Errorf("document %q is not workspace/doc", doc)
	}
	p := "/api/v1/workspaces/" + url.PathEscape(ws) + "/documents/" + url.PathEscape(name) + "/pages?path=" + url.QueryEscape(path)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+p, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "text/markdown")
	res, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return "", err
	}
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GET %s: %s", p, res.Status)
	}
	return string(body), nil
}
