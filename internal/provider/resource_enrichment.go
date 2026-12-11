package provider

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	monad "github.com/monad-inc/sdk/go"
	"github.com/monad-inc/terraform-provider-monad/internal/provider/client"
)

var _ resource.Resource = &ResourceEnrichment{}
var _ resource.ResourceWithConfigure = &ResourceEnrichment{}
var _ resource.ResourceWithImportState = &ResourceEnrichment{}
var _ resource.ResourceWithModifyPlan = &ResourceEnrichment{}

func NewResourceEnrichment() resource.Resource {
	return &ResourceEnrichment{}
}

type ResourceEnrichment struct {
	client *client.Client
}

func (r *ResourceEnrichment) Metadata(
	ctx context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = fmt.Sprintf("%s_enrichment", req.ProviderTypeName)
}

func (r *ResourceEnrichment) Configure(
	ctx context.Context,
	req resource.ConfigureRequest,
	resp *resource.ConfigureResponse,
) {
	if req.ProviderData == nil {
		return
	}

	clientData, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf(
				"Expected *ClientData, got: %T. Please report this issue to the provider developers.",
				req.ProviderData,
			),
		)
		return
	}

	r.client = clientData
}

func (r *ResourceEnrichment) Schema(
	ctx context.Context,
	req resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Monad Enrichment",

		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Enrichment identifier",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the enrichment",
				Required:            true,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Description of the enrichment",
				Optional:            true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Type of the enrichment",
				Required:            true,
			},
		},

		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{
				Create: true, Read: true, Update: true, Delete: true,
			}),
			"config": schema.SingleNestedBlock{
				MarkdownDescription: "Enrichment configuration",
				Attributes: map[string]schema.Attribute{
					"settings": schema.DynamicAttribute{
						MarkdownDescription: "Settings for the enrichment",
						Optional:            true,
					},
					"secrets": schema.DynamicAttribute{
						MarkdownDescription: "Secrets for the enrichment. Write-only: the " +
							"value is sent to the Monad API but never persisted in " +
							"Terraform state. Rotation is detected via `secrets_hash`.",
						Optional:  true,
						Sensitive: true,
						WriteOnly: true,
					},
					"secrets_hash": schema.StringAttribute{
						MarkdownDescription: "HMAC fingerprint of `secrets`, used to " +
							"detect when the write-only secret values change. Managed " +
							"by the provider.",
						Computed: true,
						// Keep the stored hash when some other attribute
						// changes; otherwise any diff (e.g. a `timeouts` block
						// after import) shows it as "known after apply".
						// modifyConnectorPlanForSecrets still marks it unknown
						// on a genuine rotation.
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
						},
					},
				},
			},
		},
	}
	withComputedMeta(resp.Schema.Attributes, true)
}

func (r *ResourceEnrichment) Create(
	ctx context.Context,
	req resource.CreateRequest,
	resp *resource.CreateResponse,
) {
	var data ResourceConnectorModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The adopt-after-timeout lookup must outlive the create timeout, so it
	// uses the parent context (request_timeout still bounds each request).
	parentCtx := ctx
	ctx, cancel := withOperationTimeout(ctx, data.Timeouts.Create, r.client.RequestTimeout, &resp.Diagnostics)
	defer cancel()
	if resp.Diagnostics.HasError() {
		return
	}

	settings, secrets, err := data.getSettingsAndSecrets()
	if err != nil {
		resp.Diagnostics.AddError("Failed to get settings and secrets", err.Error())
		return
	}

	request := monad.RoutesV3CreateEnrichmentRequest{
		Name:        data.Name.ValueStringPointer(),
		Description: data.Description.ValueStringPointer(),
		Type:        data.ComponentType.ValueStringPointer(),
		Config: &monad.SecretProcessesorEnrichmentConfig{
			Settings: &monad.SecretProcessesorEnrichmentConfigSettings{
				MapmapOfStringAny: &settings,
			},
			Secrets: &monad.SecretProcessesorEnrichmentConfigSecrets{
				MapmapOfStringAny: &secrets,
			},
		},
	}

	startedAt := time.Now().UTC()
	enrichment, monadResp, err := r.client.OrganizationEnrichmentsAPI.
		CreateEnrichment(ctx, r.client.OrganizationID).
		CreateEnrichmentRequest(monad.RoutesV3CreateEnrichmentRequestAsCreateEnrichmentRequest(&request)).
		Execute()
	createdID, ok := createOrAdopt(parentCtx, &resp.Diagnostics, adoptTarget{
		Kind:      "enrichment",
		Name:      data.Name.ValueString(),
		Type:      data.ComponentType.ValueString(),
		StartedAt: startedAt,
		List:      r.listForAdopt,
	}, enrichment.GetId(), err, monadResp)
	if !ok {
		return
	}

	// Only the computed `id` is taken from the response; name/description/type/
	// settings are plan-known and must be returned unchanged (their planned cty
	// type must be preserved — rebuilding from the response trips "Provider
	// produced inconsistent result after apply"). Secrets are write-only, so
	// they are nulled in state and fingerprinted into secrets_hash.
	data.ID = types.StringValue(createdID)
	data.setComputedMeta(enrichment.GetCreatedAt(), enrichment.GetUpdatedAt(), enrichment.ManagedBy)
	if err := finalizeConnectorSecrets(ctx, r.client.OrganizationID, &data, secrets); err != nil {
		resp.Diagnostics.AddError("Failed to fingerprint enrichment secrets", err.Error())
		return
	}
	resp.Diagnostics.Append(writeInlineSlots(ctx, resp.Private, secrets)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Trace(ctx, "created an enrichment resource")

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ResourceEnrichment) Read(
	ctx context.Context,
	req resource.ReadRequest,
	resp *resource.ReadResponse,
) {
	// No client: the provider configuration is still unknown (see
	// MonadProvider.Configure). Keep the prior state until it is known.
	if r.client == nil {
		return
	}

	var data ResourceConnectorModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ctx, cancel := withOperationTimeout(ctx, data.Timeouts.Read, r.client.RequestTimeout, &resp.Diagnostics)
	defer cancel()
	if resp.Diagnostics.HasError() {
		return
	}

	enrichment, monadResp, err := r.client.OrganizationEnrichmentsAPI.
		GetEnrichment(
			ctx,
			r.client.OrganizationID,
			data.ID.ValueString(),
		).
		Execute()
	if err != nil {
		body := getResponseBody(monadResp)
		if isNotFoundResponse(monadResp, body) {
			// Deleted outside Terraform — drop from state so the next plan
			// recreates it instead of erroring on refresh (ENG-9259).
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Client Error",
			fmt.Sprintf(
				"Unable to read enrichment, got error: %s. Response: %s",
				err,
				body,
			),
		)
		return
	}

	description := reconcileOptionalString(data.Description, enrichment.GetDescription())

	data.ID = types.StringValue(*enrichment.Id)
	data.Name = types.StringValue(*enrichment.Name)
	data.Description = description
	data.ComponentType = types.StringValue(*enrichment.Type)
	data.setComputedMeta(enrichment.GetCreatedAt(), enrichment.GetUpdatedAt(), enrichment.ManagedBy)
	if err := refreshConnectorSettings(&data, enrichment.Config.Settings); err != nil {
		resp.Diagnostics.AddError("Failed to refresh enrichment settings", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ResourceEnrichment) Update(
	ctx context.Context,
	req resource.UpdateRequest,
	resp *resource.UpdateResponse,
) {
	var data ResourceConnectorModel

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ctx, cancel := withOperationTimeout(ctx, data.Timeouts.Update, r.client.RequestTimeout, &resp.Diagnostics)
	defer cancel()
	if resp.Diagnostics.HasError() {
		return
	}

	// Write-only `secrets` are null in the plan; read them from the
	// configuration, which is the only place their values are available.
	var cfg ResourceConnectorModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	settings, secrets, err := cfg.getSettingsAndSecrets()
	if err != nil {
		resp.Diagnostics.AddError("Failed to get settings and secrets", err.Error())
		return
	}

	owned, diags := readInlineSlots(ctx, req.Private)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Re-sending an inline secret under its existing name would 409; reuse the
	// secret this enrichment already references instead (ENG-11264). The configured
	// secrets are still what gets hashed.
	sendSecrets, secretUpdates, diags := secretsForUpdate(ctx, r.client, "enrichment", data.ID.ValueString(), secrets,
		connectorSecretsChanged(&data), owned,
		func(ctx context.Context) (map[string]any, *http.Response, error) {
			current, httpResp, err := r.client.OrganizationEnrichmentsAPI.
				GetEnrichment(ctx, r.client.OrganizationID, data.ID.ValueString()).
				Execute()
			if err != nil {
				return nil, httpResp, err
			}
			return current.Config.GetSecrets(), httpResp, nil
		})
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	request := monad.RoutesV3PutEnrichmentRequest{
		Name:        data.Name.ValueStringPointer(),
		Description: data.Description.ValueStringPointer(),
		Type:        data.ComponentType.ValueStringPointer(),
		Config: &monad.SecretProcessesorEnrichmentConfig{
			Settings: &monad.SecretProcessesorEnrichmentConfigSettings{
				MapmapOfStringAny: &settings,
			},
			Secrets: &monad.SecretProcessesorEnrichmentConfigSecrets{
				MapmapOfStringAny: &sendSecrets,
			},
		},
	}

	updated, monadResp, err := r.client.OrganizationEnrichmentsAPI.
		ReplaceEnrichment(
			ctx,
			r.client.OrganizationID,
			data.ID.ValueString(),
		).
		ReplaceEnrichmentRequest(monad.RoutesV3PutEnrichmentRequestAsReplaceEnrichmentRequest(&request)).
		Execute()
	if err != nil {
		resp.Diagnostics.AddError(
			"Client Error",
			fmt.Sprintf(
				"Unable to update enrichment, got error: %s. Response: %s",
				err,
				getResponseBody(monadResp),
			),
		)
		return
	}

	// Only now that the component update has succeeded, update in place the
	// secrets it reuses, so a rejected update never changes a secret.
	resp.Diagnostics.Append(applyInPlaceSecretUpdates(ctx, r.client, "enrichment", secretUpdates)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// updated_at is computed and planned unknown on any change; take it (and
	// the other bookkeeping fields) from the response.
	data.setComputedMeta(updated.GetCreatedAt(), updated.GetUpdatedAt(), updated.ManagedBy)

	// Preserve plan-known values (see Create); data already holds
	// id/name/description/type/settings from the plan. Secrets stay write-only
	// (nulled) and secrets_hash is refreshed to match what was just sent.
	if err := finalizeConnectorSecrets(ctx, r.client.OrganizationID, &data, secrets); err != nil {
		resp.Diagnostics.AddError("Failed to fingerprint enrichment secrets", err.Error())
		return
	}
	resp.Diagnostics.Append(writeInlineSlots(ctx, resp.Private, secrets)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Trace(ctx, "updated an enrichment resource")

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ResourceEnrichment) ModifyPlan(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	if r.client == nil {
		return
	}
	modifyConnectorPlanForSecrets(ctx, r.client.OrganizationID, req, resp)
}

func (r *ResourceEnrichment) Delete(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
) {
	var data ResourceConnectorModel

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ctx, cancel := withOperationTimeout(ctx, data.Timeouts.Delete, r.client.RequestTimeout, &resp.Diagnostics)
	defer cancel()
	if resp.Diagnostics.HasError() {
		return
	}

	_, monadResp, err := r.client.OrganizationEnrichmentsAPI.
		DeleteEnrichment(
			ctx,
			r.client.OrganizationID,
			data.ID.ValueString(),
		).Execute()
	if err != nil {
		resp.Diagnostics.AddError(
			"Client Error",
			fmt.Sprintf(
				"Unable to delete enrichment, got error: %s. Response: %s",
				err,
				getResponseBody(monadResp),
			),
		)
		return
	}
}

func (r *ResourceEnrichment) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// listForAdopt is the adoptLister for enrichments.
func (r *ResourceEnrichment) listForAdopt(ctx context.Context, limit, offset int32) ([]adoptCandidate, *int32, *http.Response, error) {
	page, httpResp, err := r.client.OrganizationEnrichmentsAPI.ListEnrichments(ctx, r.client.OrganizationID).
		Limit(limit).Offset(offset).Execute()
	if err != nil || page == nil {
		return nil, nil, httpResp, err
	}
	out := make([]adoptCandidate, 0, len(page.Enrichments))
	for _, it := range page.Enrichments {
		out = append(out, adoptCandidate{ID: it.Id, Name: it.Name, Type: it.Type, CreatedAt: it.CreatedAt})
	}
	total, _ := page.Pagination.GetTotalOk()
	return out, total, httpResp, nil
}
