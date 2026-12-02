package provider

import (
	"context"
	"errors"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/plutosecurity/terraform-provider-pluto/internal/client"
)

var (
	_ resource.ResourceWithConfigure   = &legacyPolicyResource{}
	_ resource.ResourceWithImportState = &legacyPolicyResource{}
	_ resource.ResourceWithMoveState   = &legacyPolicyResource{}
)

var selectorType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"type":   types.StringType,
	"values": types.SetType{ElemType: types.StringType},
}}

var conditionType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"field":     types.StringType,
	"values":    types.SetType{ElemType: types.StringType},
	"connector": types.StringType,
}}

var conditionGroupType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"enforcement_tool": types.StringType,
	"mdm_target":       types.StringType,
	"selection_mode":   types.StringType,
	"conditions":       types.ListType{ElemType: conditionType},
}}

// explicit is the selection mode the API uses when a group names none.
const explicit = "explicit"

type legacyPolicyResource struct {
	client *client.Client
}

type legacyPolicyModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	Category        types.String `tfsdk:"category"`
	PolicyType      types.String `tfsdk:"policy_type"`
	EnforcementTool types.String `tfsdk:"enforcement_tool"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	CustomMessage   types.String `tfsdk:"custom_message"`
	NotifyEndUser   types.Bool   `tfsdk:"notify_end_user"`
	Tools           types.Set    `tfsdk:"tools"`
	TargetedScopes  types.List   `tfsdk:"targeted_scopes"`
	ConditionGroups types.List   `tfsdk:"condition_groups"`
	AutoUpdate      types.Bool   `tfsdk:"auto_update"`
	ManagedBy       types.String `tfsdk:"managed_by"`
}

type selectorModel struct {
	Type   types.String `tfsdk:"type"`
	Values []string     `tfsdk:"values"`
}

type conditionGroupModel struct {
	EnforcementTool types.String     `tfsdk:"enforcement_tool"`
	MdmTarget       types.String     `tfsdk:"mdm_target"`
	SelectionMode   types.String     `tfsdk:"selection_mode"`
	Conditions      []conditionModel `tfsdk:"conditions"`
}

type conditionModel struct {
	Field     types.String `tfsdk:"field"`
	Values    []string     `tfsdk:"values"`
	Connector types.String `tfsdk:"connector"`
}

func NewLegacyPolicyResource() resource.Resource { return &legacyPolicyResource{} }

func (r *legacyPolicyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_policy_legacy"
}

func (r *legacyPolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A Pluto policy in the 0.1 format. Use `pluto_policy` for new configuration.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"name":        schema.StringAttribute{Required: true},
			"description": schema.StringAttribute{Optional: true},
			"category": schema.StringAttribute{
				Required:      true,
				Description:   "Changing it replaces the policy.",
				PlanModifiers: replace,
			},
			"policy_type": schema.StringAttribute{
				Required: true,
			},
			"enforcement_tool": schema.StringAttribute{
				Optional:      true,
				Description:   "Required unless condition_groups name the integrations. Changing it replaces the policy.",
				PlanModifiers: replace,
			},
			"enabled":         schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"custom_message":  schema.StringAttribute{Optional: true},
			"notify_end_user": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true)},
			"tools": schema.SetAttribute{
				Optional:      true,
				Computed:      true,
				ElementType:   types.StringType,
				Description:   "Omit to leave the stored value unchanged.",
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"managed_by": schema.StringAttribute{
				Computed:    true,
				Default:     stringdefault.StaticString(client.ManagedBy),
				Description: "Always \"terraform\".",
			},
			"targeted_scopes": schema.ListNestedAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Omit to leave the stored value unchanged.",
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"type":   schema.StringAttribute{Required: true},
					"values": schema.SetAttribute{Required: true, ElementType: types.StringType},
				}},
			},
			"auto_update": schema.BoolAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Re-apply the policy when what its conditions match changes. Omit to leave the stored value unchanged.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
			},
			"condition_groups": schema.ListNestedAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "Conditions that select what the policy applies to, used in place of tools. Omit to leave the stored value unchanged.",
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"enforcement_tool": schema.StringAttribute{Required: true, Description: "The integration that enforces this group."},
					"mdm_target":       schema.StringAttribute{Optional: true, Description: "Where inside the integration the group applies."},
					"selection_mode": schema.StringAttribute{
						Optional: true,
						Computed: true,
						Default:  stringdefault.StaticString(explicit),
					},
					"conditions": schema.ListNestedAttribute{
						Required: true,
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"field":     schema.StringAttribute{Required: true},
							"values":    schema.SetAttribute{Required: true, ElementType: types.StringType},
							"connector": schema.StringAttribute{Optional: true, Description: "Leave it out on the first condition."},
						}},
					},
				}},
			},
		},
	}
}

func (r *legacyPolicyResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		r.client = c
	}
}

func (r *legacyPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg legacyPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	body := toAPI(ctx, plan, cfg, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.CreatePolicy(ctx, body)
	if err != nil {
		resp.Diagnostics.AddError("Creating Pluto policy failed", err.Error())
		return
	}
	wanted := plan.Enabled
	resp.Diagnostics.Append(fromAPI(ctx, created, &plan)...)
	keepEnabled(wanted, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *legacyPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state legacyPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.GetPolicy(ctx, state.ID.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Reading Pluto policy failed", err.Error())
		return
	}
	resp.Diagnostics.Append(fromAPI(ctx, p, &state)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *legacyPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, cfg legacyPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	body := toAPI(ctx, plan, cfg, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	updated, err := r.client.UpdatePolicy(ctx, plan.ID.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Updating Pluto policy failed", err.Error())
		return
	}
	wanted, groups := plan.Enabled, plan.ConditionGroups
	resp.Diagnostics.Append(fromAPI(ctx, updated, &plan)...)
	keepEnabled(wanted, &plan, &resp.Diagnostics)
	// Pluto applies new condition groups after it responds, so the response still holds the old ones.
	if !cfg.ConditionGroups.IsNull() {
		plan.ConditionGroups = groups
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *legacyPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state legacyPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.DeletePolicy(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Deleting Pluto policy failed", err.Error())
	}
}

func (r *legacyPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// keepEnabled handles a policy Pluto saved disabled although the plan enables it. Terraform requires
// the planned value in state, and an error would taint a new policy, so this warns instead: the next
// refresh reads the policy as disabled and the plan shows it as drift until it can be enabled.
func keepEnabled(wanted types.Bool, m *legacyPolicyModel, diags *diag.Diagnostics) {
	if wanted.ValueBool() && !m.Enabled.ValueBool() {
		m.Enabled = wanted
		diags.AddWarning("Pluto saved the policy disabled",
			"Pluto saves a policy disabled until the integration that enforces it is connected. "+
				"Connect it in Pluto, then apply again.")
	}
}

// toAPI builds the write body from the plan. A list left out of the configuration is not sent, which
// leaves the stored value alone: the plan holds the prior state there, and sending it back would
// return stale values, or tools beside condition groups, which the API refuses.
func toAPI(ctx context.Context, m, cfg legacyPolicyModel, diags *diag.Diagnostics) client.Policy {
	p := client.Policy{
		Name:            m.Name.ValueString(),
		Description:     m.Description.ValueStringPointer(),
		Category:        m.Category.ValueString(),
		PolicyType:      m.PolicyType.ValueString(),
		EnforcementTool: m.EnforcementTool.ValueStringPointer(),
		Enabled:         m.Enabled.ValueBool(),
		CustomMessage:   m.CustomMessage.ValueStringPointer(),
		NotifyEndUser:   m.NotifyEndUser.ValueBool(),
	}
	if !cfg.Tools.IsNull() {
		var names []string
		diags.Append(m.Tools.ElementsAs(ctx, &names, false)...)
		tools := make([]client.Tool, 0, len(names))
		for _, n := range names {
			tools = append(tools, client.Tool{Type: "tool", DisplayName: n})
		}
		p.SelectedTools = &tools
	}
	if !cfg.TargetedScopes.IsNull() {
		var selectors []selectorModel
		diags.Append(m.TargetedScopes.ElementsAs(ctx, &selectors, false)...)
		p.TargetedScopes = make([]client.Selector, 0, len(selectors))
		for _, s := range selectors {
			p.TargetedScopes = append(p.TargetedScopes, client.Selector{Type: s.Type.ValueString(), Values: s.Values})
		}
	}
	if !cfg.AutoUpdate.IsNull() {
		p.AutoUpdate = m.AutoUpdate.ValueBoolPointer()
	}
	if !cfg.ConditionGroups.IsNull() {
		var groups []conditionGroupModel
		diags.Append(m.ConditionGroups.ElementsAs(ctx, &groups, false)...)
		out := make([]client.ConditionGroup, 0, len(groups))
		for _, g := range groups {
			conditions := make([]client.Condition, 0, len(g.Conditions))
			for _, c := range g.Conditions {
				conditions = append(conditions, client.Condition{
					Field: c.Field.ValueString(), Values: c.Values, Connector: c.Connector.ValueStringPointer(),
				})
			}
			out = append(out, client.ConditionGroup{
				Conditions:      conditions,
				EnforcementTool: g.EnforcementTool.ValueString(),
				MdmTarget:       g.MdmTarget.ValueStringPointer(),
				SelectionMode:   g.SelectionMode.ValueStringPointer(),
			})
			// Without enforcement_tool, the policy is enforced by the integrations its groups name.
			if p.EnforcementTool == nil && !slices.Contains(p.EnforcementTools, g.EnforcementTool.ValueString()) {
				p.EnforcementTools = append(p.EnforcementTools, g.EnforcementTool.ValueString())
			}
		}
		p.ConditionGroups = &out
	}
	return p
}

func fromAPI(ctx context.Context, p *client.Policy, m *legacyPolicyModel) diag.Diagnostics {
	var diags diag.Diagnostics
	m.ID = types.StringValue(p.ID)
	m.Name = types.StringValue(p.Name)
	m.Description = types.StringPointerValue(p.Description)
	m.Category = types.StringValue(p.Category)
	m.PolicyType = types.StringValue(p.PolicyType)
	m.EnforcementTool = types.StringPointerValue(p.EnforcementTool)
	m.Enabled = types.BoolValue(p.Enabled)
	m.CustomMessage = types.StringPointerValue(p.CustomMessage)
	m.NotifyEndUser = types.BoolValue(p.NotifyEndUser)
	m.ManagedBy = types.StringPointerValue(p.ManagedBy)
	m.AutoUpdate = types.BoolValue(p.AutoUpdate != nil && *p.AutoUpdate)

	names := []string{}
	if p.SelectedTools != nil {
		for _, t := range *p.SelectedTools {
			names = append(names, t.DisplayName)
		}
	}
	tools, d := types.SetValueFrom(ctx, types.StringType, names)
	diags.Append(d...)
	m.Tools = tools

	selectors := make([]selectorModel, 0, len(p.TargetedScopes))
	for _, s := range p.TargetedScopes {
		selectors = append(selectors, selectorModel{Type: types.StringValue(s.Type), Values: s.Values})
	}
	scopes, d := types.ListValueFrom(ctx, selectorType, selectors)
	diags.Append(d...)
	m.TargetedScopes = scopes

	groups := []conditionGroupModel{}
	if p.ConditionGroups != nil {
		for _, g := range *p.ConditionGroups {
			conditions := make([]conditionModel, 0, len(g.Conditions))
			for _, c := range g.Conditions {
				conditions = append(conditions, conditionModel{
					Field: types.StringValue(c.Field), Values: c.Values, Connector: types.StringPointerValue(c.Connector),
				})
			}
			mode := explicit
			if g.SelectionMode != nil {
				mode = *g.SelectionMode
			}
			groups = append(groups, conditionGroupModel{
				EnforcementTool: types.StringValue(g.EnforcementTool),
				MdmTarget:       types.StringPointerValue(g.MdmTarget),
				SelectionMode:   types.StringValue(mode),
				Conditions:      conditions,
			})
		}
	}
	conditionGroups, d := types.ListValueFrom(ctx, conditionGroupType, groups)
	diags.Append(d...)
	m.ConditionGroups = conditionGroups
	return diags
}

// MoveState takes over a pluto_policy written by provider 0.1, whose schema this resource keeps.
func (r *legacyPolicyResource) MoveState(ctx context.Context) []resource.StateMover {
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	return []resource.StateMover{{
		SourceSchema: &schemaResp.Schema,
		StateMover: func(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
			if req.SourceTypeName != "pluto_policy" || req.SourceState == nil {
				return
			}
			var moved legacyPolicyModel
			resp.Diagnostics.Append(req.SourceState.Get(ctx, &moved)...)
			resp.Diagnostics.Append(resp.TargetState.Set(ctx, moved)...)
		},
	}}
}
