package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// fakeAPI is an in-memory stand-in for the Pluto policy API.
type fakeAPI struct {
	mu       sync.Mutex
	policies map[string]map[string]any
	tags     map[string][]map[string]any
	nextID   int
	// connected says whether the "Unconnected integration" is connected yet.
	connected bool
	// applying marks policies whose new condition groups Pluto has not applied yet.
	applying map[string]bool
}

func newFakeAPI(t *testing.T) (*fakeAPI, *httptest.Server) {
	f := &fakeAPI{policies: map[string]map[string]any{}, tags: map[string][]map[string]any{}, applying: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer pluto_test" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/api/ext/v1/tags" {
		_ = json.NewEncoder(w).Encode(map[string]any{"items": f.tags[r.URL.Query().Get("entity_type")]}) //nolint:errcheck // test server
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/ext/v1/policies/")
	var body map[string]any
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck // GET and DELETE carry no body
	}
	switch {
	case body["extension_condition_groups"] != nil && body["selected_tools"] != nil:
		http.Error(w, "condition groups and tools cannot be combined", http.StatusBadRequest)
		return
	case r.Method == http.MethodPost && r.URL.Path == "/api/ext/v1/policies":
		f.nextID++
		id = fmt.Sprintf("p%d", f.nextID)
		body["id"], body["status"] = id, "active"
		if _, ok := body["targeted_scopes"]; !ok || body["targeted_scopes"] == nil {
			body["targeted_scopes"] = []any{}
		}
		if body["extension_condition_groups"] != nil {
			body["selected_tools"] = []any{map[string]any{"type": "example_item", "display_name": "Matched item"}}
			for _, g := range body["extension_condition_groups"].([]any) {
				g.(map[string]any)["display_names"] = map[string]any{}
			}
		}
		f.policies[id] = body
	case f.policies[id] == nil:
		http.NotFound(w, r)
		return
	case r.Method == http.MethodPatch:
		if _, ok := body["category"]; ok {
			http.Error(w, "category cannot be changed", http.StatusBadRequest)
			return
		}
		if _, ok := body["enforcement_tool"]; ok {
			http.Error(w, "enforcement integration cannot be changed", http.StatusBadRequest)
			return
		}
		// Like the API, new condition groups apply after the response: it still shows the old ones,
		// and the policy reads as deleting while they apply.
		stale := map[string]any{}
		for k, v := range f.policies[id] {
			stale[k] = v
		}
		for k, v := range body {
			f.policies[id][k] = v
		}
		if body["extension_condition_groups"] != nil {
			f.applying[id] = true
			_ = json.NewEncoder(w).Encode(stale) //nolint:errcheck // test server
			return
		}
	case f.applying[id]:
		delete(f.applying, id)
		deleting := map[string]any{"status": "deleting"}
		for k, v := range f.policies[id] {
			if k != "status" {
				deleting[k] = v
			}
		}
		_ = json.NewEncoder(w).Encode(deleting) //nolint:errcheck // test server
		return
	case r.Method == http.MethodDelete:
		f.policies[id]["status"] = "deleting"
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true}) //nolint:errcheck // test server
		return
	}
	// Like the API, a policy whose integration is not connected is saved disabled.
	if f.policies[id]["enforcement_tool"] == "Unconnected integration" && !f.connected {
		f.policies[id]["enabled"] = false
	}
	_ = json.NewEncoder(w).Encode(f.policies[id]) //nolint:errcheck // test server
}

func (f *fakeAPI) policy(id string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.policies[id]
}

func providers() map[string]func() (tfprotov6.ProviderServer, error) {
	return map[string]func() (tfprotov6.ProviderServer, error){
		"pluto": providerserver.NewProtocol6WithError(New("test")()),
	}
}

func config(host, name, tools string) string {
	return fmt.Sprintf(`
provider "pluto" {
  host    = %q
  api_key = "pluto_test"
}

resource "pluto_policy_legacy" "example" {
  name             = %q
  category         = "Example category"
  policy_type      = "block"
  enforcement_tool = "Example integration"
  tools            = [%s]
  targeted_scopes = [{
    type   = "user_department"
    values = ["Engineering"]
  }]
}
`, host, name, tools)
}

func TestPolicyLifecycle(t *testing.T) {
	api, srv := newFakeAPI(t)
	const addr = "pluto_policy_legacy.example"
	var id string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providers(),
		Steps: []resource.TestStep{
			{
				Config: config(srv.URL, "Example policy", `"Tool A", "Tool B"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "tools.#", "2"),
					resource.TestCheckResourceAttr(addr, "enabled", "true"),
					resource.TestCheckResourceAttr(addr, "targeted_scopes.0.values.0", "Engineering"),
					func(s *terraform.State) error {
						id = s.RootModule().Resources[addr].Primary.ID
						if got := api.policy(id)["managed_by"]; got != "terraform" {
							return fmt.Errorf("managed_by = %v, want terraform", got)
						}
						return nil
					},
				),
			},
			{
				Config: config(srv.URL, "Example policy", `"Tool A"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "name", "Example policy"),
					resource.TestCheckResourceAttr(addr, "tools.#", "1"),
				),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// An edit outside Terraform is drift: the next apply puts the configured value back.
				PreConfig: func() { api.policy(id)["name"] = "Edited elsewhere" },
				Config:    config(srv.URL, "Example policy", `"Tool A"`),
				Check: func(*terraform.State) error {
					if got := api.policy(id)["name"]; got != "Example policy" {
						return fmt.Errorf("name after apply = %v, want the configured name", got)
					}
					return nil
				},
			},
		},
		CheckDestroy: func(*terraform.State) error {
			if got := api.policy(id)["status"]; got != "deleting" {
				return fmt.Errorf("status after destroy = %v, want deleting", got)
			}
			return nil
		},
	})
}

func TestOmittedToolsAreLeftAlone(t *testing.T) {
	api, srv := newFakeAPI(t)
	cfg := fmt.Sprintf(`
provider "pluto" {
  host    = %q
  api_key = "pluto_test"
}

resource "pluto_policy_legacy" "detect" {
  name        = "Example policy"
  category         = "Example category"
  policy_type      = "detect"
  enforcement_tool = "Example tool"
}
`, srv.URL)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providers(),
		Steps: []resource.TestStep{{
			Config: cfg,
			Check: func(s *terraform.State) error {
				id := s.RootModule().Resources["pluto_policy_legacy.detect"].Primary.ID
				for _, key := range []string{"selected_tools", "auto_update", "extension_condition_groups"} {
					if _, sent := api.policy(id)[key]; sent {
						return fmt.Errorf("%s was sent although it is not configured", key)
					}
				}
				return nil
			},
		}},
	})
}

func TestAnImportedPolicyIsMarkedOnApply(t *testing.T) {
	api, srv := newFakeAPI(t)
	api.policies["p1"] = map[string]any{
		"id": "p1", "status": "active", "name": "Imported policy", "category": "Example category",
		"policy_type": "detect", "enforcement_tool": "Example tool", "enabled": true, "notify_end_user": true,
		"selected_tools": []any{}, "targeted_scopes": []any{},
	}
	cfg := fmt.Sprintf(`
provider "pluto" {
  host    = %q
  api_key = "pluto_test"
}

import {
  to = pluto_policy_legacy.imported
  id = "p1"
}

resource "pluto_policy_legacy" "imported" {
  name             = "Imported policy"
  category         = "Example category"
  policy_type      = "detect"
  enforcement_tool = "Example tool"
  tools            = []
  targeted_scopes  = []
}
`, srv.URL)
	marked := func(*terraform.State) error {
		if got := api.policy("p1")["managed_by"]; got != "terraform" {
			return fmt.Errorf("managed_by = %v, want terraform", got)
		}
		return nil
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providers(),
		Steps: []resource.TestStep{
			{Config: cfg, Check: marked},
			{
				PreConfig: func() { delete(api.policy("p1"), "managed_by") },
				Config:    cfg,
				Check:     marked,
			},
		},
	})
}

func groupConfig(host, values string) string {
	return fmt.Sprintf(`
provider "pluto" {
  host    = %q
  api_key = "pluto_test"
}

data "pluto_tag" "example" {
  entity_type = "example_type"
  name        = "Example tag"
}

resource "pluto_policy_legacy" "grouped" {
  name        = "Example policy"
  category    = "Example category"
  policy_type = "block"
  auto_update = true
  condition_groups = [{
    enforcement_tool = "example_integration"
    conditions = [
      { field = "example_field", values = [%s] },
      { field = "example_tag_field", values = [data.pluto_tag.example.id], connector = "or" },
    ]
  }]
}
`, host, values)
}

func TestTagConditionGroups(t *testing.T) {
	api, srv := newFakeAPI(t)
	api.tags["example_type"] = []map[string]any{{"id": "t1", "name": "Example tag"}, {"id": "t2", "name": "Other tag"}}
	const addr = "pluto_policy_legacy.grouped"
	sent := func(id, key string) any { return api.policy(id)[key] }
	var id string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providers(),
		Steps: []resource.TestStep{
			{
				Config: groupConfig(srv.URL, `"Value A"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "condition_groups.0.conditions.1.values.0", "t1"),
					resource.TestCheckResourceAttr(addr, "condition_groups.0.selection_mode", "explicit"),
					func(s *terraform.State) error {
						id = s.RootModule().Resources[addr].Primary.ID
						if got := fmt.Sprint(sent(id, "enforcement_tools")); got != "[example_integration]" {
							return fmt.Errorf("enforcement_tools = %s, want the groups' integrations", got)
						}
						if got := sent(id, "auto_update"); got != true {
							return fmt.Errorf("auto_update = %v, want true", got)
						}
						if v, ok := api.policy(id)["enforcement_tool"]; ok {
							return fmt.Errorf("enforcement_tool = %v, want it left out beside enforcement_tools", v)
						}
						return nil
					},
				),
			},
			{
				// The stored tools must not be sent back beside the groups.
				Config: groupConfig(srv.URL, `"Value A", "Value B"`),
				Check:  resource.TestCheckResourceAttr(addr, "condition_groups.0.conditions.0.values.#", "2"),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestUnknownTagFails(t *testing.T) {
	_, srv := newFakeAPI(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providers(),
		Steps: []resource.TestStep{{
			Config:      groupConfig(srv.URL, `"Value A"`),
			ExpectError: regexp.MustCompile(`No example_type tag named "Example tag"`),
		}},
	})
}

func TestAPolicySavedDisabledShowsAsDrift(t *testing.T) {
	api, srv := newFakeAPI(t)
	cfg := fmt.Sprintf(`
provider "pluto" {
  host    = %q
  api_key = "pluto_test"
}

resource "pluto_policy_legacy" "waiting" {
  name             = "Example policy"
  category         = "Example category"
  policy_type      = "block"
  enforcement_tool = "Unconnected integration"
}
`, srv.URL)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: providers(),
		Steps: []resource.TestStep{
			{
				// The apply succeeds, and the next plan wants to enable the policy, not replace it.
				Config:             cfg,
				ExpectNonEmptyPlan: true,
			},
			{
				PreConfig: func() { api.mu.Lock(); api.connected = true; api.mu.Unlock() },
				Config:    cfg,
				Check: func(*terraform.State) error {
					if got := api.policy("p1")["enabled"]; got != true {
						return fmt.Errorf("enabled = %v, want the policy enabled once it can be", got)
					}
					return nil
				},
			},
		},
	})
}
