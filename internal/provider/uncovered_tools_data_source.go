package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/plutosecurity/terraform-provider-pluto/internal/client"
)

var _ datasource.DataSourceWithConfigure = &uncoveredToolsDataSource{}

type uncoveredToolsDataSource struct {
	client *client.Client
}

type uncoveredToolsModel struct {
	PolicyID types.String           `tfsdk:"policy_id"`
	Tools    []client.UncoveredTool `tfsdk:"tools"`
}

func NewUncoveredToolsDataSource() datasource.DataSource { return &uncoveredToolsDataSource{} }

func (d *uncoveredToolsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_policy_uncovered_tools"
}

func (d *uncoveredToolsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The tools a policy could block that no enabled policy enforces yet, " +
			"such as a tool added to the catalog since the policy was written.",
		Attributes: map[string]schema.Attribute{
			"policy_id": schema.StringAttribute{Required: true},
			"tools": schema.ListNestedAttribute{
				Computed: true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name":     schema.StringAttribute{Computed: true},
					"category": schema.StringAttribute{Computed: true},
				}},
			},
		},
	}
}

func (d *uncoveredToolsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		d.client = c
	}
}

func (d *uncoveredToolsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m uncoveredToolsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tools, err := d.client.UncoveredTools(ctx, m.PolicyID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading the policy's uncovered tools failed", err.Error())
		return
	}
	m.Tools = append([]client.UncoveredTool{}, tools...)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}
