// Package cloudflareaccess reads who may change an edge: every API token
// a Cloudflare account owns, with the permission groups its policies allow.
// Each token is a principal, with the groups that change something. It
// reads with a token that holds Account API Tokens Read, which sees each
// token's name and policies, never its value. A token that cannot list
// tokens is a gap on every edge principal, never a failed run.
package cloudflareaccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/orchard-suite/trellis/internal/estate"
	"github.com/orchard-suite/trellis/internal/obs"
	"github.com/orchard-suite/trellis/internal/sources"
)

// Source reads one account's tokens.
type Source struct {
	base    string
	account string
	token   string
	http    *http.Client
	log     *slog.Logger
}

// New makes the source. base is https://api.cloudflare.com/client/v4
// unless set.
func New(base, account, token string, client *http.Client, log *slog.Logger) (*Source, error) {
	if account == "" {
		return nil, errors.New("cloudflare_access needs an account")
	}
	if base == "" {
		base = "https://api.cloudflare.com/client/v4"
	}
	return &Source{base: strings.TrimRight(base, "/"), account: account, token: token, http: client, log: log}, nil
}

func init() {
	sources.Register("cloudflare_access", func(node *yaml.Node, env sources.Env) (sources.Source, error) {
		var c struct {
			URL     string `yaml:"url"`
			Account string `yaml:"account"`
			Token   string `yaml:"token"`
		}
		if err := sources.Decode(node, &c); err != nil {
			return nil, err
		}
		return New(c.URL, c.Account, c.Token, obs.Client(30*time.Second), env.Log)
	})
}

// Facts are what the source writes.
func (s *Source) Facts() []string { return []string{"principal", "edge_access"} }

// Token is one API token as the list returns it.
type Token struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Status   string `json:"status"`
	Policies []struct {
		Effect           string `json:"effect"`
		PermissionGroups []struct {
			Name string `json:"name"`
		} `json:"permission_groups"`
	} `json:"policies"`
}

// Principal is the edge_access fact: the token, whether it can be used,
// and the permission groups it is allowed that change something.
type Principal struct {
	Account string   `json:"account"`
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Status  string   `json:"status"`
	Groups  []string `json:"groups"`
	Writes  []string `json:"writes"`
}

// Collect lists the account's tokens, page by page.
func (s *Source) Collect(ctx context.Context, e *estate.Writer) error {
	var all []Token
	for page := 1; ; page++ {
		var res struct {
			Success    bool    `json:"success"`
			Result     []Token `json:"result"`
			ResultInfo struct {
				TotalPages int `json:"total_pages"`
			} `json:"result_info"`
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		code, err := s.get(ctx, "/accounts/"+s.account+"/tokens?per_page=50&page="+strconv.Itoa(page), &res)
		if err != nil {
			return err
		}
		if code == http.StatusUnauthorized || code == http.StatusForbidden || !res.Success {
			why := strconv.Itoa(code)
			if len(res.Errors) > 0 {
				why += " " + res.Errors[0].Message
			}
			e.Gap("principal", "edge_access", "the account's tokens were not listed: "+why)
			s.log.WarnContext(ctx, "cloudflare tokens not listed", "status", code)
			return nil
		}
		all = append(all, res.Result...)
		if page >= res.ResultInfo.TotalPages {
			break
		}
	}
	n, err := Shape(e, s.account, all)
	if err != nil {
		return err
	}
	s.log.InfoContext(ctx, "cloudflare access read", "tokens", n)
	return nil
}

func (s *Source) get(ctx context.Context, path string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	res, err := s.http.Do(req)
	if err != nil {
		return 0, fmt.Errorf("cloudflare GET %s: %w", strings.SplitN(path, "?", 2)[0], err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return 0, err
	}
	if res.StatusCode >= 500 {
		return 0, fmt.Errorf("cloudflare GET %s: %d", strings.SplitN(path, "?", 2)[0], res.StatusCode)
	}
	_ = json.Unmarshal(body, out)
	return res.StatusCode, nil
}

// Shape is a pure function from the tokens to one principal each, keyed
// cloudflare/<token id>. A group changes something unless its name says it
// only reads.
func Shape(e *estate.Writer, account string, tokens []Token) (int, error) {
	sort.Slice(tokens, func(i, j int) bool { return tokens[i].ID < tokens[j].ID })
	for _, t := range tokens {
		p := Principal{Account: account, ID: t.ID, Name: t.Name, Status: t.Status, Groups: []string{}, Writes: []string{}}
		seen := map[string]bool{}
		for _, pol := range t.Policies {
			if pol.Effect != "allow" {
				continue
			}
			for _, g := range pol.PermissionGroups {
				if seen[g.Name] {
					continue
				}
				seen[g.Name] = true
				p.Groups = append(p.Groups, g.Name)
				if !strings.HasSuffix(g.Name, " Read") {
					p.Writes = append(p.Writes, g.Name)
				}
			}
		}
		sort.Strings(p.Groups)
		sort.Strings(p.Writes)
		h := e.Subject("principal", "cloudflare/"+t.ID, t.Name)
		if err := h.Set("principal", map[string]any{"system": "cloudflare"}); err != nil {
			return 0, err
		}
		if err := h.Set("edge_access", p); err != nil {
			return 0, err
		}
	}
	return len(tokens), nil
}
