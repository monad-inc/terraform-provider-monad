package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/monad-inc/terraform-provider-monad/internal/provider/client"
)

// deferUnconfiguredDataSourceRead handles a data source read while the
// provider has no client, which happens when its configuration is still
// unknown at plan time (see MonadProvider.Configure): for example an aliased
// provider whose organization_id is a monad_organization being created in the
// same apply. It returns true when the caller must return without reading.
//
// A resource keeps its prior state in this case, but a data source has none,
// and returning early is not safe either: the framework seeds the response
// state from the configuration, so every computed attribute would come back
// null as if it were the real result, and a data source read during plan is
// not read again at apply. So defer the read when Terraform allows it, and
// otherwise fail with a diagnostic naming the fix.
func deferUnconfiguredDataSourceRead(ctx context.Context, c *client.Client, req datasource.ReadRequest, resp *datasource.ReadResponse) bool {
	if c != nil {
		return false
	}
	if req.ClientCapabilities.DeferralAllowed {
		// Mirror what the framework sends for a provider-level deferral: an
		// unknown object in place of the configuration.
		resp.State.Raw = tftypes.NewValue(resp.State.Schema.Type().TerraformType(ctx), tftypes.UnknownValue)
		resp.Deferred = &datasource.Deferred{Reason: datasource.DeferredReasonProviderConfigUnknown}
		return true
	}
	resp.Diagnostics.AddError(
		"Provider configuration is not known yet",
		"This data source uses a provider whose configuration depends on a value that is only "+
			"known after apply, such as the id of a monad_organization being created in the same "+
			"run, so it cannot be read during plan. Add that resource to the data source's "+
			"depends_on (for example depends_on = [monad_organization.example]) so Terraform "+
			"reads it during apply instead.",
	)
	return true
}
