package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/plutosecurity/terraform-provider-pluto/internal/client"
)

var _ datasource.DataSourceWithConfigure = &tagDataSource{}

type tagDataSource struct {
	client *client.Client
}

type tagModel struct {
	ID         types.String `tfsdk:"id"`
	EntityType types.String `tfsdk:"entity_type"`
	Name       types.String `tfsdk:"name"`
}

func NewTagDataSource() datasource.DataSource { return &tagDataSource{} }

func (d *tagDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tag"
}

func (d *tagDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up a Pluto tag by name, for use in a policy's condition_groups.",
		Attributes: map[string]schema.Attribute{
			"entity_type": schema.StringAttribute{Required: true, Description: "The kind of item the tag is on."},
			"name":        schema.StringAttribute{Required: true},
			"id":          schema.StringAttribute{Computed: true},
		},
	}
}

func (d *tagDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client.Client); ok {
		d.client = c
	}
}

func (d *tagDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m tagModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tags, err := d.client.ListTags(ctx, m.EntityType.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Listing Pluto tags failed", err.Error())
		return
	}
	for _, t := range tags {
		if t.Name == m.Name.ValueString() {
			m.ID = types.StringValue(t.ID)
			resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
			return
		}
	}
	resp.Diagnostics.AddError("Tag not found", "No "+m.EntityType.ValueString()+" tag named \""+m.Name.ValueString()+"\".")
}
