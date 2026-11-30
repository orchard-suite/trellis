package azureaccess

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/orchard-suite/trellis/internal/azure"
	"github.com/orchard-suite/trellis/internal/estate"
)

const (
	sub         = "/subscriptions/00000000-0000-0000-0000-000000000001"
	contributor = "/providers/Microsoft.Authorization/roleDefinitions/b24988ac-6180-42a0-ab88-20f7382dd24c"
	officer     = "/providers/Microsoft.Authorization/roleDefinitions/b86a8fe4-44ce-4948-aee5-eccb2c155cd7"
	reader      = "/providers/Microsoft.Authorization/roleDefinitions/acdd72a7-3385-48ef-bd42-f606fba81ae7"
)

func api(t *testing.T) *azure.Management {
	t.Helper()
	roles := map[string]string{
		"b24988ac-6180-42a0-ab88-20f7382dd24c": `{"properties":{"roleName":"Contributor","permissions":[{"actions":["*"],"notActions":["Microsoft.Authorization/*/Write"]}]}}`,
		"b86a8fe4-44ce-4948-aee5-eccb2c155cd7": `{"properties":{"roleName":"Key Vault Secrets Officer","permissions":[{"actions":["Microsoft.Authorization/*/read","Microsoft.Resources/deployments/*","Microsoft.KeyVault/vaults/*/read"],"notActions":[]}]}}`,
		"acdd72a7-3385-48ef-bd42-f606fba81ae7": `{"properties":{"roleName":"Reader","permissions":[{"actions":["*/read"],"notActions":[]}]}}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "resources") && r.Method == http.MethodPost {
			var body struct {
				Query string `json:"query"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if strings.HasPrefix(body.Query, "authorizationresources") {
				_, _ = io.WriteString(w, `{"data":[
				 {"id":"a1","principal_id":"P-DEPLOY","principal_type":"ServicePrincipal","role_id":"`+sub+contributor+`","scope":"`+sub+`"},
				 {"id":"a2","principal_id":"p-app","principal_type":"ServicePrincipal","role_id":"`+sub+officer+`","scope":"`+sub+`/resourceGroups/common/providers/Microsoft.KeyVault/vaults/acme/secrets/api-key"},
				 {"id":"a3","principal_id":"p-app","principal_type":"ServicePrincipal","role_id":"`+sub+reader+`","scope":"`+sub+`"},
				 {"id":"a4","principal_id":"p-gone","principal_type":"User","role_id":"`+sub+`/providers/Microsoft.Authorization/roleDefinitions/deleted","scope":"`+sub+`"}
				]}`)
				return
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"/x/app","name":"acme-app","principal_id":"p-app"}]}`)
			return
		}
		id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		body, ok := roles[id]
		if !ok {
			http.Error(w, `{"error":{"code":"RoleDefinitionDoesNotExist"}}`, http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return azure.NewManagement(srv.URL, func(context.Context) (string, error) { return "tok", nil }, srv.Client())
}

func principal(t *testing.T, e *estate.Estate, key string) (*estate.Subject, Principal) {
	t.Helper()
	s, ok := e.Find("principal", key)
	if !ok {
		t.Fatalf("no principal %s", key)
	}
	raw, _ := json.Marshal(s.Facts["cloud_access"].Value)
	var p Principal
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return s, p
}

func TestCollect(t *testing.T) {
	s, err := New(api(t), azure.Scope{Subscriptions: []string{"S"}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	e := estate.New(time.Now())
	if err := s.Collect(context.Background(), e.Writer("test")); err != nil {
		t.Fatal(err)
	}
	if n := len(e.Of("principal")); n != 3 {
		t.Fatalf("principals: %d", n)
	}

	_, deploy := principal(t, e, "azure/p-deploy")
	if len(deploy.Grants) != 1 || deploy.Grants[0].Role != "Contributor" || len(deploy.Grants[0].Writes) != 1 || deploy.Grants[0].Writes[0] != "*" {
		t.Errorf("Contributor on the subscription writes everything: %+v", deploy.Grants)
	}

	app, p := principal(t, e, "azure/p-app")
	if app.Title != "acme-app" || p.Identity != "acme-app" {
		t.Errorf("a managed identity is titled by its name: %q %+v", app.Title, p)
	}
	if len(p.Grants) != 2 {
		t.Fatalf("app grants: %+v", p.Grants)
	}
	for _, g := range p.Grants {
		if len(g.Writes) != 0 {
			t.Errorf("neither reading nor a deployment action at one secret changes anything there: %+v", g)
		}
	}

	if _, gone := principal(t, e, "azure/p-gone"); len(gone.Grants) != 1 || len(gone.Grants[0].Writes) != 0 {
		t.Errorf("a role that is gone grants nothing: %+v", gone.Grants)
	}
}

func TestWrites(t *testing.T) {
	cases := []struct {
		actions, not []string
		scope        string
		want         int
	}{
		{[]string{"Microsoft.Web/sites/write"}, nil, sub + "/resourceGroups/rg", 1},
		{[]string{"Microsoft.Web/sites/write"}, nil, sub + "/resourceGroups/rg/providers/Microsoft.KeyVault/vaults/v", 0},
		{[]string{"Microsoft.KeyVault/vaults/write"}, nil, sub + "/resourceGroups/rg/providers/Microsoft.KeyVault/vaults/v", 1},
		{[]string{"*"}, nil, "/providers/Microsoft.Management/managementGroups/root", 1},
		{[]string{"Microsoft.Web/sites/write"}, []string{"microsoft.web/sites/write"}, sub, 0},
		{[]string{"*/read"}, nil, sub, 0},
	}
	for i, c := range cases {
		if got := writes(c.actions, c.not, c.scope); len(got) != c.want {
			t.Errorf("case %d: %v", i, got)
		}
	}
}
