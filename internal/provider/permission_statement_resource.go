package provider

import (
	"context"
	"encoding/json"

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
	_ resource.Resource                   = (*permissionStatementResource)(nil)
	_ resource.ResourceWithConfigure      = (*permissionStatementResource)(nil)
	_ resource.ResourceWithImportState    = (*permissionStatementResource)(nil)
	_ resource.ResourceWithValidateConfig = (*permissionStatementResource)(nil)
)

// permissionStatementResource manages one statement in the account's Sign-In
// resource-based policy.
//
// The API has no update: PutResourcePermissionStatement always mints a new
// statement id. Every configurable attribute therefore requires replacement, and
// the create-before-destroy that Terraform runs by default is what keeps a
// perimeter change from leaving a window with no statement at all.
type permissionStatementResource struct {
	client *signin.Client
}

func NewPermissionStatementResource() resource.Resource {
	return &permissionStatementResource{}
}

type permissionStatementModel struct {
	StatementID       types.String `tfsdk:"statement_id"`
	SourceIP          types.String `tfsdk:"source_ip"`
	SourceVPC         types.String `tfsdk:"source_vpc"`
	VPCSourceIP       types.String `tfsdk:"vpc_source_ip"`
	SigninSourceVPCE  types.String `tfsdk:"signin_source_vpce"`
	ConsoleSourceVPCE types.String `tfsdk:"console_source_vpce"`
	RequestedRegion   types.String `tfsdk:"requested_region"`
	ExcludedPrincipal types.String `tfsdk:"excluded_principal"`
	ConditionJSON     types.String `tfsdk:"condition_json"`
}

func (r *permissionStatementResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_permission_statement"
}

// replaceOnChange is the plan modifier every configurable attribute gets, since
// the API cannot update a statement in place.
func replaceOnChange() []planmodifier.String {
	return []planmodifier.String{stringplanmodifier.RequiresReplace()}
}

func (r *permissionStatementResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "One statement of the account's AWS Sign-In resource-based policy. Statements are inert until `awssignin_console_authorization_configuration` enables enforcement.",
		Attributes: map[string]schema.Attribute{
			"statement_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Server-assigned statement id, returned by the API and used as the Terraform id.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"source_ip": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Public source CIDR permitted to sign in. Sign-in is judged on the address the browser presents, so this needs no VPN routing - unlike an IAM `aws:SourceIp` condition on API calls.",
				PlanModifiers:       replaceOnChange(),
			},
			"source_vpc": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "VPC id permitted to sign in. Requires `requested_region`, because VPC ids are unique only within a region.",
				PlanModifiers:       replaceOnChange(),
			},
			"vpc_source_ip": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Private source address within the VPC.",
				PlanModifiers:       replaceOnChange(),
			},
			"signin_source_vpce": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Sign-In VPC endpoint id. Requires `requested_region`.",
				PlanModifiers:       replaceOnChange(),
			},
			"console_source_vpce": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Console VPC endpoint id. Requires `requested_region`.",
				PlanModifiers:       replaceOnChange(),
			},
			"requested_region": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Region the sign-in request must target. Required by the API whenever a VPC or VPC endpoint is given.",
				PlanModifiers:       replaceOnChange(),
			},
			"excluded_principal": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Principal ARN exempt from this statement - the break-glass. AWS gates the ROOT USER too, blocking it before the password prompt, so a statement with no exclusion can lock every human out of the account and leave only a 72-hour AWS Support recovery link.",
				PlanModifiers:       replaceOnChange(),
			},
			"condition_json": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The condition block the service actually stored, as JSON. Read back on every refresh so a statement edited outside Terraform shows up as a diff instead of staying invisible.",
			},
		},
	}
}

func (r *permissionStatementResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

// ValidateConfig catches the two configurations that produce a policy nobody
// can sign in through. Both are caught at PLAN time on purpose: the API accepts
// them, and the first time you would learn otherwise is when the console stops
// answering for everyone.
func (r *permissionStatementResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg permissionStatementModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Unknown values (a CIDR from another resource) cannot be judged yet; the
	// service still enforces its own validation at apply.
	anyUnknown := cfg.SourceIP.IsUnknown() || cfg.SourceVPC.IsUnknown() || cfg.VPCSourceIP.IsUnknown() ||
		cfg.SigninSourceVPCE.IsUnknown() || cfg.ConsoleSourceVPCE.IsUnknown()

	networkSet := !cfg.SourceIP.IsNull() || !cfg.SourceVPC.IsNull() || !cfg.VPCSourceIP.IsNull() ||
		!cfg.SigninSourceVPCE.IsNull() || !cfg.ConsoleSourceVPCE.IsNull()

	if !anyUnknown && !networkSet {
		resp.Diagnostics.AddError(
			"Statement permits no network",
			"Set at least one of source_ip, source_vpc, vpc_source_ip, signin_source_vpce or console_source_vpce. "+
				"A statement with no network permits nothing, and once console authorization is enabled that denies every sign-in.",
		)
	}

	// AWS requires requested_region whenever a VPC or endpoint is named, because
	// VPC ids are unique only within a region - without it a policy can match a
	// same-named VPC somewhere else.
	vpcScoped := !cfg.SourceVPC.IsNull() || !cfg.SigninSourceVPCE.IsNull() || !cfg.ConsoleSourceVPCE.IsNull()
	if vpcScoped && cfg.RequestedRegion.IsNull() {
		resp.Diagnostics.AddAttributeError(
			path.Root("requested_region"),
			"requested_region is required with a VPC or VPC endpoint",
			"AWS requires requested_region whenever source_vpc, signin_source_vpce or console_source_vpce is set: VPC ids are unique only within a region.",
		)
	}

	if cfg.ExcludedPrincipal.IsNull() {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("excluded_principal"),
			"No break-glass principal on this statement",
			"AWS gates the root user too, blocking it before the password prompt. With no excluded principal, a wrong network value locks every human out of the account and the only way back is a 72-hour AWS Support recovery link.",
		)
	}
}

func (r *permissionStatementResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan permissionStatementModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	out, err := r.client.PutResourcePermissionStatement(ctx, &signin.PutResourcePermissionStatementInput{
		ClientToken:       aws.String(newClientToken()),
		SourceIp:          stringOrNil(plan.SourceIP),
		SourceVpc:         stringOrNil(plan.SourceVPC),
		VpcSourceIp:       stringOrNil(plan.VPCSourceIP),
		SigninSourceVpce:  stringOrNil(plan.SigninSourceVPCE),
		ConsoleSourceVpce: stringOrNil(plan.ConsoleSourceVPCE),
		RequestedRegion:   stringOrNil(plan.RequestedRegion),
		ExcludedPrincipal: stringOrNil(plan.ExcludedPrincipal),
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to create Sign-In permission statement", err.Error())
		return
	}

	plan.StatementID = types.StringValue(aws.ToString(out.StatementId))
	plan.ConditionJSON = r.readConditionJSON(ctx, plan.StatementID.ValueString(), &resp.Diagnostics)

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *permissionStatementResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state permissionStatementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	summary, err := r.findStatement(ctx, state.StatementID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to read Sign-In permission statements", err.Error())
		return
	}
	if summary == nil {
		// Deleted outside Terraform - and for this resource that means the
		// perimeter quietly widened, so it must resurface as a plan.
		resp.State.RemoveResource(ctx)
		return
	}

	state.ConditionJSON = types.StringValue(marshalCondition(summary.Condition))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update exists only to satisfy the interface: every configurable attribute
// carries RequiresReplace, so the framework never calls it.
func (r *permissionStatementResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError(
		"Update not supported",
		"The Sign-In API cannot modify a statement in place; every attribute requires replacement. Reaching this is a provider bug.",
	)
}

func (r *permissionStatementResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state permissionStatementModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	_, err := r.client.DeleteResourcePermissionStatement(ctx, &signin.DeleteResourcePermissionStatementInput{
		StatementId: aws.String(state.StatementID.ValueString()),
		ClientToken: aws.String(newClientToken()),
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to delete Sign-In permission statement", err.Error())
	}
}

func (r *permissionStatementResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("statement_id"), req, resp)
}

// findStatement pages the account's statements looking for one id. The API has
// no get-by-id, so this is the only way to detect drift.
func (r *permissionStatementResource) findStatement(ctx context.Context, id string) (*statementSummary, error) {
	var token *string
	for {
		out, err := r.client.ListResourcePermissionStatements(ctx, &signin.ListResourcePermissionStatementsInput{
			NextToken: token,
		})
		if err != nil {
			return nil, err
		}
		for _, s := range out.PermissionStatements {
			if aws.ToString(s.Sid) == id {
				return &statementSummary{Condition: s.Condition}, nil
			}
		}
		if out.NextToken == nil || aws.ToString(out.NextToken) == "" {
			return nil, nil
		}
		token = out.NextToken
	}
}

type statementSummary struct {
	Condition map[string]map[string][]string
}

func (r *permissionStatementResource) readConditionJSON(ctx context.Context, id string, diags interface{ AddWarning(string, string) }) types.String {
	summary, err := r.findStatement(ctx, id)
	if err != nil || summary == nil {
		// Non-fatal: the statement was created, and a missing read-back should not
		// fail an apply that already changed the account.
		diags.AddWarning(
			"Created statement could not be read back",
			"The statement was created but its condition could not be read; the next refresh will fill it in.",
		)
		return types.StringValue("")
	}
	return types.StringValue(marshalCondition(summary.Condition))
}

func marshalCondition(condition map[string]map[string][]string) string {
	if len(condition) == 0 {
		return ""
	}
	encoded, err := json.Marshal(condition)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func stringOrNil(v types.String) *string {
	if v.IsNull() || v.ValueString() == "" {
		return nil
	}
	return aws.String(v.ValueString())
}
