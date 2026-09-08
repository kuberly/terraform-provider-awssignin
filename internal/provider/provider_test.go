package provider

import (
	"context"
	"encoding/json"
	"testing"

	fwdatasource "github.com/hashicorp/terraform-plugin-framework/datasource"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// TestResourceSchemasAreValid runs the framework's own schema validation. It is
// the cheap test that catches the mistakes a compiler cannot: an attribute that
// is neither required, optional nor computed, a bad nested type, a plan modifier
// on the wrong kind of attribute.
func TestResourceSchemasAreValid(t *testing.T) {
	t.Parallel()

	resources := map[string]func() fwresource.Resource{
		"permission_statement":                NewPermissionStatementResource,
		"console_authorization_configuration": NewConsoleAuthorizationConfigurationResource,
	}

	for name, newResource := range resources {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			resp := &fwresource.SchemaResponse{}
			newResource().Schema(ctx, fwresource.SchemaRequest{}, resp)

			if resp.Diagnostics.HasError() {
				t.Fatalf("schema diagnostics: %s", resp.Diagnostics)
			}
			if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
				t.Fatalf("schema implementation invalid: %s", diags)
			}
		})
	}
}

func TestDataSourceSchemaIsValid(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	resp := &fwdatasource.SchemaResponse{}
	NewResourcePolicyDataSource().Schema(ctx, fwdatasource.SchemaRequest{}, resp)

	if resp.Diagnostics.HasError() {
		t.Fatalf("schema diagnostics: %s", resp.Diagnostics)
	}
	if diags := resp.Schema.ValidateImplementation(ctx); diags.HasError() {
		t.Fatalf("schema implementation invalid: %s", diags)
	}
}

// TestEveryConfigurableAttributeRequiresReplace pins the API's central
// constraint: PutResourcePermissionStatement always mints a NEW statement id, so
// there is no in-place update. If someone later drops a RequiresReplace, an edit
// would silently do nothing to the account while the plan claims success.
func TestEveryConfigurableAttributeRequiresReplace(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	resp := &fwresource.SchemaResponse{}
	NewPermissionStatementResource().Schema(ctx, fwresource.SchemaRequest{}, resp)

	checked := 0
	for name, attr := range resp.Schema.Attributes {
		if !attr.IsOptional() && !attr.IsRequired() {
			continue // computed-only attributes are not configurable
		}

		stringAttr, ok := attr.(schema.StringAttribute)
		if !ok {
			t.Fatalf("attribute %s is not a StringAttribute; this test needs updating", name)
		}

		if !hasRequiresReplace(ctx, stringAttr.PlanModifiers) {
			t.Fatalf("attribute %s is configurable but does not require replacement; "+
				"the API cannot update a statement in place, so an edit would leave the account unchanged", name)
		}
		checked++
	}

	if checked == 0 {
		t.Fatal("no configurable attributes were checked - the test is not testing anything")
	}
}

// hasRequiresReplace looks for the RequiresReplace modifier by its own
// description rather than by type assertion, because the framework returns an
// unexported type.
func hasRequiresReplace(ctx context.Context, modifiers []planmodifier.String) bool {
	want := stringplanmodifier.RequiresReplace().Description(ctx)
	for _, m := range modifiers {
		if m.Description(ctx) == want {
			return true
		}
	}
	return false
}

func TestMarshalCondition(t *testing.T) {
	t.Parallel()

	if got := marshalCondition(nil); got != "" {
		t.Fatalf("nil condition should marshal to empty string, got %q", got)
	}

	condition := map[string]map[string][]string{
		"NotIpAddress": {"aws:SourceIp": {"203.0.113.0/24"}},
	}
	got := marshalCondition(condition)

	var round map[string]map[string][]string
	if err := json.Unmarshal([]byte(got), &round); err != nil {
		t.Fatalf("condition did not round-trip: %v", err)
	}
	if round["NotIpAddress"]["aws:SourceIp"][0] != "203.0.113.0/24" {
		t.Fatalf("condition lost its value: %s", got)
	}
}

func TestStringOrNilTreatsEmptyAsUnset(t *testing.T) {
	t.Parallel()

	// An empty string must become nil, not an empty API field: sending
	// SourceIp="" would create a statement permitting no network, which denies
	// every sign-in once enforcement is on.
	if got := stringOrNil(types.StringValue("")); got != nil {
		t.Fatalf("empty string should be nil, got %q", *got)
	}
	if got := stringOrNil(types.StringNull()); got != nil {
		t.Fatalf("null should be nil, got %q", *got)
	}
	got := stringOrNil(types.StringValue("203.0.113.0/24"))
	if got == nil || *got != "203.0.113.0/24" {
		t.Fatalf("value did not survive: %v", got)
	}
}

func TestClientTokensAreUnique(t *testing.T) {
	t.Parallel()

	seen := make(map[string]struct{}, 1000)
	for i := 0; i < 1000; i++ {
		token := newClientToken()
		if _, dup := seen[token]; dup {
			t.Fatalf("duplicate client token %q after %d draws", token, i)
		}
		seen[token] = struct{}{}
	}
}
