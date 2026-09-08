package provider

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/signin"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = (*consoleAuthorizationResource)(nil)
	_ resource.ResourceWithConfigure   = (*consoleAuthorizationResource)(nil)
	_ resource.ResourceWithImportState = (*consoleAuthorizationResource)(nil)
)

// consoleAuthorizationResource is the switch that makes permission statements
// enforce. Creating it turns the gate on; destroying it turns the gate off and
// leaves the statements in place.
//
// This is the resource that can lock every human out of an account, so it is
// also the documented recovery path: SigV4 is unaffected by the gate, which
// means `terraform destroy` on this one resource - or any credential calling
// DeleteConsoleAuthorizationConfiguration - restores console access.
type consoleAuthorizationResource struct {
	client *signin.Client
}

func NewConsoleAuthorizationConfigurationResource() resource.Resource {
	return &consoleAuthorizationResource{}
}

type consoleAuthorizationModel struct {
	TargetID types.String `tfsdk:"target_id"`
	Enabled  types.Bool   `tfsdk:"console_authorization_enabled"`
	Scope    types.String `tfsdk:"scope"`
}

func (r *consoleAuthorizationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_console_authorization_configuration"
}

func (r *consoleAuthorizationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Enables enforcement of the account's Sign-In permission statements. Without this resource the statements exist and do nothing. Destroying it disables enforcement and keeps the statements.",
		Attributes: map[string]schema.Attribute{
			"target_id": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Account id, or organization id when enforcing through an RCP. Note that an organization target does not reach the management account - AWS exempts it from every RCP, which is why the account-level resource-based policy is the only option there.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"console_authorization_enabled": schema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the service reports enforcement as on. Read back on refresh, so a gate disabled out of band during an incident shows as a diff.",
			},
			"scope": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Scope the service reports for this configuration (account or organization).",
			},
		},
	}
}

func (r *consoleAuthorizationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *consoleAuthorizationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan consoleAuthorizationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	_, err := r.client.PutConsoleAuthorizationConfiguration(ctx, &signin.PutConsoleAuthorizationConfigurationInput{
		TargetId: aws.String(plan.TargetID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to enable console authorization", err.Error())
		return
	}

	r.refresh(ctx, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *consoleAuthorizationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state consoleAuthorizationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	out, err := r.client.GetConsoleAuthorizationConfiguration(ctx, &signin.GetConsoleAuthorizationConfigurationInput{
		TargetId: aws.String(state.TargetID.ValueString()),
	})
	if err != nil {
		// A configuration that is gone reads as an error, and the honest response
		// is to plan its recreation rather than to fail the refresh.
		resp.State.RemoveResource(ctx)
		return
	}
	if out.ConsoleAuthorizationEnabled != nil && !*out.ConsoleAuthorizationEnabled {
		resp.State.RemoveResource(ctx)
		return
	}

	state.Enabled = types.BoolValue(aws.ToBool(out.ConsoleAuthorizationEnabled))
	state.Scope = types.StringValue(aws.ToString(out.Scope))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is unreachable: target_id is the only configurable attribute and it
// requires replacement.
func (r *consoleAuthorizationResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError(
		"Update not supported",
		"target_id requires replacement, so this is never called. Reaching it is a provider bug.",
	)
}

func (r *consoleAuthorizationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state consoleAuthorizationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	_, err := r.client.DeleteConsoleAuthorizationConfiguration(ctx, &signin.DeleteConsoleAuthorizationConfigurationInput{
		TargetId: aws.String(state.TargetID.ValueString()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to disable console authorization", err.Error())
	}
}

func (r *consoleAuthorizationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("target_id"), req, resp)
}

func (r *consoleAuthorizationResource) refresh(ctx context.Context, model *consoleAuthorizationModel, diags interface{ AddWarning(string, string) }) {
	out, err := r.client.GetConsoleAuthorizationConfiguration(ctx, &signin.GetConsoleAuthorizationConfigurationInput{
		TargetId: aws.String(model.TargetID.ValueString()),
	})
	if err != nil {
		diags.AddWarning(
			"Console authorization could not be read back",
			"Enforcement was enabled but its state could not be read; the next refresh will fill it in.",
		)
		model.Enabled = types.BoolValue(true)
		model.Scope = types.StringValue("")
		return
	}
	model.Enabled = types.BoolValue(aws.ToBool(out.ConsoleAuthorizationEnabled))
	model.Scope = types.StringValue(aws.ToString(out.Scope))
}
