package provider

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/function"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/monad-inc/terraform-provider-monad/internal/provider/client"
)

var _ provider.Provider = &MonadProvider{}
var _ provider.ProviderWithFunctions = &MonadProvider{}
var _ provider.ProviderWithEphemeralResources = &MonadProvider{}

type MonadProvider struct {
	version        string
	organizationID string
}

type MonadProviderModel struct {
	BaseURL        types.String `tfsdk:"base_url"`
	APIToken       types.String `tfsdk:"api_token"`
	OrganizationID types.String `tfsdk:"organization_id"`
	UseInsecure    types.Bool   `tfsdk:"use_insecure"`
	RequestTimeout types.String `tfsdk:"request_timeout"`
}

func (p *MonadProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "monad"
	resp.Version = p.version
}

func (p *MonadProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"base_url": schema.StringAttribute{
				MarkdownDescription: "Base URL of the Monad platform, without the `/api` suffix. Can also be set with the MONAD_BASE_URL environment variable. Defaults to `https://app.monad.com`.",
				Optional:            true,
			},
			"api_token": schema.StringAttribute{
				MarkdownDescription: "API token for authentication. Can also be set with the MONAD_API_TOKEN environment variable.",
				Optional:            true,
				Sensitive:           true,
			},
			"organization_id": schema.StringAttribute{
				MarkdownDescription: "Organization ID for all resources. Can also be set with the MONAD_ORGANIZATION_ID environment variable.",
				Optional:            true,
			},
			"use_insecure": schema.BoolAttribute{
				MarkdownDescription: "Set to true to skip TLS verification. Not recommended for production use. Can also be set with the MONAD_USE_INSECURE environment variable.",
				Optional:            true,
			},
			"request_timeout": schema.StringAttribute{
				MarkdownDescription: "Per-request timeout for calls to the Monad API, as a Go duration (e.g. `5m`, `90s`). " +
					"Defaults to `5m`. Pipeline creation can take over a minute when several pipelines are created " +
					"concurrently; a budget that is too short makes Terraform record a create as failed while the API " +
					"finishes it. Can also be set with the MONAD_REQUEST_TIMEOUT environment variable.",
				Optional: true,
			},
		},
	}
}

func (p *MonadProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data MonadProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)

	if resp.Diagnostics.HasError() {
		return
	}

	// A setting that depends on a resource not yet created (for example an
	// aliased provider whose organization_id is a monad_organization being
	// created in the same apply) is unknown during plan. Configure nothing
	// rather than fail: resources plan without a client, and Terraform
	// configures the provider again with the real values before applying.
	if data.BaseURL.IsUnknown() || data.APIToken.IsUnknown() || data.OrganizationID.IsUnknown() ||
		data.UseInsecure.IsUnknown() || data.RequestTimeout.IsUnknown() {
		tflog.Debug(ctx, "provider configuration has unknown values; deferring client setup to apply")
		return
	}

	baseURL := os.Getenv("MONAD_BASE_URL")
	if !data.BaseURL.IsNull() {
		baseURL = data.BaseURL.ValueString()
	}

	if baseURL == "" {
		baseURL = "https://app.monad.com"
	}

	apiToken := os.Getenv("MONAD_API_TOKEN")
	if !data.APIToken.IsNull() {
		apiToken = data.APIToken.ValueString()
	}

	if apiToken == "" {
		resp.Diagnostics.AddError(
			"Unable to find API token",
			"API token cannot be an empty string. Set the api_token attribute in the provider configuration or the MONAD_API_TOKEN environment variable.",
		)
	}

	organizationID := os.Getenv("MONAD_ORGANIZATION_ID")
	if !data.OrganizationID.IsNull() {
		organizationID = data.OrganizationID.ValueString()
	}

	if organizationID == "" {
		resp.Diagnostics.AddError(
			"Unable to find organization ID",
			"Organization ID cannot be an empty string. Set the organization_id attribute in the provider configuration or the MONAD_ORGANIZATION_ID environment variable.",
		)
	}

	isInsecure := false
	if !data.UseInsecure.IsNull() {
		isInsecure = data.UseInsecure.ValueBool()
	} else if os.Getenv("MONAD_USE_INSECURE") == "true" {
		isInsecure = true
	}

	timeoutStr := os.Getenv("MONAD_REQUEST_TIMEOUT")
	if !data.RequestTimeout.IsNull() {
		timeoutStr = data.RequestTimeout.ValueString()
	}
	requestTimeout, err := parseRequestTimeout(timeoutStr)
	if err != nil {
		resp.Diagnostics.AddAttributeError(
			path.Root("request_timeout"),
			"Invalid request_timeout",
			err.Error(),
		)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	client := client.NewMonadAPIClient(baseURL, apiToken, organizationID, isInsecure, requestTimeout)
	p.organizationID = organizationID

	resp.DataSourceData = client
	resp.ResourceData = client
}

// parseRequestTimeout turns the practitioner's `request_timeout` (or the
// MONAD_REQUEST_TIMEOUT environment variable) into a duration. Empty means
// "use the client default"; anything else must be a positive Go duration.
func parseRequestTimeout(s string) (time.Duration, error) {
	if s == "" {
		return client.DefaultRequestTimeout, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a valid duration (use Go syntax such as \"5m\" or \"90s\"): %v", s, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("request_timeout must be greater than zero, got %q", s)
	}
	return d, nil
}

func (p *MonadProvider) Resources(ctx context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		NewResourceInput,
		NewResourceOutput,
		NewResourceTransform,
		NewResourceSecret,
		NewResourceSSOConnection,
		NewResourcePipeline,
		NewResourceEnrichment,
		NewResourceAlertRule,
		NewResourceAPIKey,
		NewResourceRole,
		NewResourceOrganization,
		NewResourceStorageCostRates,
	}
}

func (p *MonadProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewDataSourcePermissions,
		NewDataSourceRole,
		NewDataSourceInput,
		NewDataSourceOutput,
		NewDataSourceTransform,
		NewDataSourceEnrichment,
		NewDataSourcePipeline,
		NewDataSourceSecret,
		NewDataSourceInputType,
		NewDataSourceOutputType,
		NewDataSourceEnrichmentType,
		NewDataSourceTransformType,
		NewDataSourceAlertRuleType,
		NewDataSourceCommunityTransform,
	}
}

func (p *MonadProvider) EphemeralResources(ctx context.Context) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{}
}

func (p *MonadProvider) Functions(ctx context.Context) []func() function.Function {
	return []func() function.Function{}
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &MonadProvider{
			version: version,
		}
	}
}
