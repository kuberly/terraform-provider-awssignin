package provider

import (
	"context"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/signin"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// writeRegion is where AWS accepts Sign-In policy writes. Policies replicate
// globally from it; sending a write anywhere else fails, which is a surprising
// enough default that the provider supplies it rather than making every module
// remember.
const writeRegion = "us-east-1"

var _ provider.Provider = (*signinProvider)(nil)

type signinProvider struct {
	version string
}

// New returns the provider entry point. version is stamped at build time.
func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &signinProvider{version: version}
	}
}

type providerModel struct {
	Region  types.String `tfsdk:"region"`
	Profile types.String `tfsdk:"profile"`
}

func (p *signinProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "awssignin"
	resp.Version = p.version
}

func (p *signinProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages the AWS Sign-In console network gate: resource permission statements and the console authorization configuration that makes them enforce.",
		Attributes: map[string]schema.Attribute{
			"region": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Region for API calls. Defaults to `us-east-1`, the only region that accepts Sign-In policy writes; policies replicate globally from there.",
			},
			"profile": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Shared-config profile to use. Omit to take credentials from the standard AWS chain, which is what the Kuberly runner relies on.",
			},
		},
	}
}

func (p *signinProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	region := writeRegion
	if !cfg.Region.IsNull() && cfg.Region.ValueString() != "" {
		region = cfg.Region.ValueString()
	}

	opts := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(region)}
	if !cfg.Profile.IsNull() && cfg.Profile.ValueString() != "" {
		opts = append(opts, awsconfig.WithSharedConfigProfile(cfg.Profile.ValueString()))
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to load AWS configuration",
			"The provider could not resolve AWS credentials or region: "+err.Error(),
		)
		return
	}

	client := signin.NewFromConfig(awsCfg)
	resp.ResourceData = client
	resp.DataSourceData = client
}

func (p *signinProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewPermissionStatementResource,
		NewConsoleAuthorizationConfigurationResource,
	}
}

func (p *signinProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewResourcePolicyDataSource,
	}
}

// clientFrom pulls the configured client out of the framework's provider data,
// reporting the one mistake that produces it: a resource wired into a provider
// that failed to configure.
func clientFrom(providerData any, diagsTarget interface{ AddError(string, string) }) *signin.Client {
	if providerData == nil {
		return nil
	}
	client, ok := providerData.(*signin.Client)
	if !ok {
		diagsTarget.AddError(
			"Unexpected provider data",
			"Expected *signin.Client. This is a provider bug, not a configuration error.",
		)
		return nil
	}
	return client
}
