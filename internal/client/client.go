// Package client calls the Pluto policy API.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ManagedBy is written on every policy this provider creates or updates.
const ManagedBy = "terraform"

var ErrNotFound = errors.New("policy not found")

type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

func New(host, apiKey string) *Client {
	return &Client{
		baseURL: strings.TrimRight(host, "/") + "/api/ext/v1",
		apiKey:  apiKey,
		http:    &http.Client{Timeout: 60 * time.Second},
	}
}

type Selector struct {
	Type   string   `json:"type"`
	Values []string `json:"values"`
}

type Tool struct {
	Type        string `json:"type"`
	DisplayName string `json:"display_name"`
}

// Condition is one row of a condition group. Connector is empty on the first row.
type Condition struct {
	Field     string   `json:"field"`
	Values    []string `json:"values"`
	Connector *string  `json:"connector"`
}

// ConditionGroup selects items by condition, and names the integration that enforces it.
type ConditionGroup struct {
	Conditions      []Condition `json:"conditions"`
	EnforcementTool string      `json:"enforcement_tool"`
	MdmTarget       *string     `json:"mdm_target"`
	SelectionMode   *string     `json:"selection_mode"`
}

type Tag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Policy is both the write body and the read shape. Category and EnforcementTool are not sent on update.
type Policy struct {
	ID              string  `json:"id,omitempty"`
	Name            string  `json:"name"`
	Description     *string `json:"description"`
	Category        string  `json:"category,omitempty"`
	PolicyType      string  `json:"policy_type"`
	EnforcementTool *string `json:"enforcement_tool,omitempty"`
	// EnforcementTools is sent instead of EnforcementTool when the condition groups name the integrations.
	EnforcementTools []string          `json:"enforcement_tools,omitempty"`
	Enabled          bool              `json:"enabled"`
	CustomMessage    *string           `json:"custom_message"`
	NotifyEndUser    bool              `json:"notify_end_user"`
	TargetedScopes   []Selector        `json:"targeted_scopes"`
	SelectedTools    *[]Tool           `json:"selected_tools,omitempty"`
	ConditionGroups  *[]ConditionGroup `json:"extension_condition_groups,omitempty"`
	AutoUpdate       *bool             `json:"auto_update,omitempty"`
	ManagedBy        *string           `json:"managed_by"`
}

func (c *Client) ListTags(ctx context.Context, entityType string) ([]Tag, error) {
	var out struct {
		Items []Tag `json:"items"`
	}
	return out.Items, c.do(ctx, http.MethodGet, "/tags?entity_type="+url.QueryEscape(entityType), nil, &out)
}

func (c *Client) GetPolicy(ctx context.Context, id string) (*Policy, error) {
	var p Policy
	return &p, c.do(ctx, http.MethodGet, "/policies/"+id, nil, &p)
}

func (c *Client) CreatePolicy(ctx context.Context, p Policy) (*Policy, error) {
	var out Policy
	return &out, c.do(ctx, http.MethodPost, "/policies", stamp(p), &out)
}

func (c *Client) UpdatePolicy(ctx context.Context, id string, p Policy) (*Policy, error) {
	p.Category, p.EnforcementTool = "", nil
	var out Policy
	return &out, c.do(ctx, http.MethodPatch, "/policies/"+id, stamp(p), &out)
}

func (c *Client) DeletePolicy(ctx context.Context, id string) error {
	err := c.do(ctx, http.MethodDelete, "/policies/"+id, nil, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

func stamp(p Policy) Policy {
	managedBy := ManagedBy
	p.ManagedBy = &managedBy
	p.ID = ""
	return p
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close() //nolint:errcheck // draining response body
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}
