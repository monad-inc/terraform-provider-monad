package provider

import (
	"context"
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// nullObject returns an object of typ with every attribute null, except id
// (when the schema has one), so a Read gets past any "no id" early return and
// reaches the point where it would call the API.
func nullObject(typ tftypes.Object) tftypes.Value {
	vals := map[string]tftypes.Value{}
	for k, at := range typ.AttributeTypes {
		vals[k] = tftypes.NewValue(at, nil)
	}
	if at, ok := typ.AttributeTypes["id"]; ok && at.Is(tftypes.String) {
		vals["id"] = tftypes.NewValue(tftypes.String, "test-id")
	}
	return tftypes.NewValue(typ, vals)
}

// noPanic runs fn and turns a panic into a test failure, so one crashing Read
// does not hide the others.
func noPanic(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("panicked: %v", r)
		}
	}()
	fn()
}

// TestReadWithoutClientEveryResource: when the provider configuration is
// unknown at plan time, Configure sets up no client (an aliased provider whose
// organization_id is a monad_organization being created). Terraform can still
// refresh a resource then, so every Read must keep its prior state instead of
// dereferencing the nil client.
func TestReadWithoutClientEveryResource(t *testing.T) {
	ctx := context.Background()
	for _, newResource := range (&MonadProvider{}).Resources(ctx) {
		r := newResource()
		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "monad"}, &meta)

		t.Run(meta.TypeName, func(t *testing.T) {
			if c, ok := r.(resource.ResourceWithConfigure); ok {
				var cresp resource.ConfigureResponse
				c.Configure(ctx, resource.ConfigureRequest{ProviderData: nil}, &cresp)
				require.False(t, cresp.Diagnostics.HasError(), "%v", cresp.Diagnostics)
			}
			var s resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &s)
			prior := nullObject(s.Schema.Type().TerraformType(ctx).(tftypes.Object))

			req := resource.ReadRequest{State: tfsdk.State{Schema: s.Schema, Raw: prior}}
			resp := &resource.ReadResponse{State: tfsdk.State{Schema: s.Schema, Raw: prior.Copy()}}
			noPanic(t, func() { r.Read(ctx, req, resp) })

			assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.Equal(prior), "prior state must be kept")
		})
	}
}

// TestReadWithoutClientEveryDataSource: Terraform reads a data source during
// plan even when only its provider's configuration is unknown. A data source
// has no prior state to keep, so each must defer when Terraform allows it and
// otherwise fail with a diagnostic, never crash or return the bare config.
func TestReadWithoutClientEveryDataSource(t *testing.T) {
	ctx := context.Background()
	for _, newDataSource := range (&MonadProvider{}).DataSources(ctx) {
		d := newDataSource()
		var meta datasource.MetadataResponse
		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "monad"}, &meta)

		for _, deferralAllowed := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/deferral_allowed=%t", meta.TypeName, deferralAllowed), func(t *testing.T) {
				if c, ok := d.(datasource.DataSourceWithConfigure); ok {
					var cresp datasource.ConfigureResponse
					c.Configure(ctx, datasource.ConfigureRequest{ProviderData: nil}, &cresp)
					require.False(t, cresp.Diagnostics.HasError(), "%v", cresp.Diagnostics)
				}
				var s datasource.SchemaResponse
				d.Schema(ctx, datasource.SchemaRequest{}, &s)
				typ := s.Schema.Type().TerraformType(ctx)
				config := nullObject(typ.(tftypes.Object))

				req := datasource.ReadRequest{
					Config:             tfsdk.Config{Schema: s.Schema, Raw: config},
					ClientCapabilities: datasource.ReadClientCapabilities{DeferralAllowed: deferralAllowed},
				}
				// The framework seeds the response state with the config.
				resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s.Schema, Raw: config.Copy()}}
				noPanic(t, func() { d.Read(ctx, req, resp) })

				if deferralAllowed {
					require.NotNil(t, resp.Deferred, "read must be deferred")
					assert.Equal(t, datasource.DeferredReasonProviderConfigUnknown, resp.Deferred.Reason)
					assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
					assert.True(t, resp.State.Raw.Equal(tftypes.NewValue(typ, tftypes.UnknownValue)),
						"deferred state must be unknown, not the config")
					return
				}
				assert.Nil(t, resp.Deferred, "Terraform did not allow deferral")
				require.True(t, resp.Diagnostics.HasError(), "must fail rather than return the bare config")
				assert.Equal(t, "Provider configuration is not known yet", resp.Diagnostics.Errors()[0].Summary())
			})
		}
	}
}
