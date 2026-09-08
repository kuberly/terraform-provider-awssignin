package provider

import (
	"context"
	"encoding/json"

	"github.com/aws/aws-sdk-go-v2/service/signin"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSource              = (*resourcePolicyDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*resourcePolicyDataSource)(nil)
)

// resourcePolicyDataSource returns the consolidated policy the service built
// from every statement in the account - the thing that is actually evaluated at
// sign-in, as opposed to the statements Terraform believes it created.
type resourcePolicyDataSource struct {
	client *signin.Client
}

func NewResourcePolicyDataSource() datasource.DataSource {
	return &resourcePolicyDataSource{}
}

type resourcePolicyModel struct {
	PolicyJSON types.String `tfsdk:"policy_json"`
}

func (d *resourcePolicyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_resource_policy"
}

func (d *resourcePolicyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The account's consolidated AWS Sign-In resource-based policy - what the service actually evaluates. Read it before enabling enforcement, and after, to confirm the policy matches the statements you think you wrote.",
		Attributes: map[string]schema.Attribute{
			"policy_json": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The consolidated policy, JSON-encoded.",
			},
		},
	}
}

func (d *resourcePolicyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (d *resourcePolicyDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	out, err := d.client.GetResourcePolicy(ctx, &signin.GetResourcePolicyInput{})
	if err != nil {
		resp.Diagnostics.AddError("Unable to read the Sign-In resource policy", err.Error())
		return
	}

	encoded, err := json.Marshal(out.SigninResourceBasedPolicy)
	if err != nil {
		resp.Diagnostics.AddError("Unable to encode the Sign-In resource policy", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &resourcePolicyModel{
		PolicyJSON: types.StringValue(string(encoded)),
	})...)
}
