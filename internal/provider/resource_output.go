package provider

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	monad "github.com/monad-inc/sdk/go"
	"github.com/monad-inc/terraform-provider-monad/internal/provider/client"
)

var _ resource.Resource = &ResourceOutput{}
var _ resource.ResourceWithConfigure = &ResourceOutput{}
var _ resource.ResourceWithImportState = &ResourceOutput{}
var _ resource.ResourceWithModifyPlan = &ResourceOutput{}

func NewResourceOutput() resource.Resource {
	return &ResourceOutput{}
}

type ResourceOutput struct {
	client *client.Client
}

func (r *ResourceOutput) Metadata(
	ctx context.Context,
	req resource.MetadataRequest,
	resp *resource.MetadataResponse,
) {
	resp.TypeName = fmt.Sprintf("%s_output", req.ProviderTypeName)
}

func (r *ResourceOutput) Schema(
	ctx context.Context,
	req resource.SchemaRequest,
	resp *resource.SchemaResponse,
) {
	resp.Schema = getConnectorSchema(ctx)
}

func (r *ResourceOutput) Configure(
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

func (r *ResourceOutput) Create(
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

	request := monad.RoutesV2CreateOutputRequest{
		Name:        data.Name.ValueStringPointer(),
		Description: data.Description.ValueStringPointer(),
		Type:        data.ComponentType.ValueStringPointer(),
		Config: &monad.SecretProcessesorOutputConfig{
			Settings: &monad.SecretProcessesorOutputConfigSettings{
				MapmapOfStringAny: &settings,
			},
			Secrets: &monad.SecretProcessesorOutputConfigSecrets{
				MapmapOfStringAny: &secrets,
			},
		},
	}

	startedAt := time.Now().UTC()
	output, monadResp, err := r.client.OrganizationOutputsAPI.
		CreateOutput(ctx, r.client.OrganizationID).
		CreateOutputRequest(monad.RoutesV2CreateOutputRequestAsCreateOutputRequest(&request)).
		Execute()
	createdID, ok := createOrAdopt(parentCtx, &resp.Diagnostics, adoptTarget{
		Kind:      "output",
		Name:      data.Name.ValueString(),
		Type:      data.ComponentType.ValueString(),
		StartedAt: startedAt,
		List:      r.listForAdopt,
	}, output.GetId(), err, monadResp)
	if !ok {
		return
	}

	// Only the computed `id` is taken from the response; name/description/type/
	// settings are plan-known and must be returned unchanged (their planned cty
	// type must be preserved — rebuilding from the response trips "Provider
	// produced inconsistent result after apply"). Secrets are write-only, so
	// they are nulled in state and fingerprinted into secrets_hash.
	data.ID = types.StringValue(createdID)
	data.setComputedMeta(output.GetCreatedAt(), output.GetUpdatedAt(), output.ManagedBy)
	if err := finalizeConnectorSecrets(ctx, r.client.OrganizationID, &data, secrets); err != nil {
		resp.Diagnostics.AddError("Failed to fingerprint output secrets", err.Error())
		return
	}
	resp.Diagnostics.Append(writeInlineSlots(ctx, resp.Private, secrets)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Trace(ctx, "created a output resource")

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ResourceOutput) Read(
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

	output, monadResp, err := r.client.OrganizationOutputsAPI.
		GetOrganizationOutput(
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
				"Unable to read output, got error: %s. Response: %s",
				err,
				body,
			),
		)
		return
	}

	description := reconcileOptionalString(data.Description, output.GetDescription())

	data.ID = types.StringValue(*output.Id)
	data.Name = types.StringValue(*output.Name)
	data.Description = description
	data.ComponentType = types.StringValue(*output.Type)
	data.setComputedMeta(output.GetCreatedAt(), output.GetUpdatedAt(), output.ManagedBy)
	if err := refreshConnectorSettings(&data, output.Config.Settings); err != nil {
		resp.Diagnostics.AddError("Failed to refresh output settings", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ResourceOutput) Update(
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
	// secret this output already references instead (ENG-11264). The configured
	// secrets are still what gets hashed.
	sendSecrets, secretUpdates, diags := secretsForUpdate(ctx, r.client, "output", data.ID.ValueString(), secrets,
		connectorSecretsChanged(&data), owned,
		func(ctx context.Context) (map[string]any, *http.Response, error) {
			current, httpResp, err := r.client.OrganizationOutputsAPI.
				GetOrganizationOutput(ctx, r.client.OrganizationID, data.ID.ValueString()).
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

	request := monad.RoutesV2PutOutputRequest{
		Name:        data.Name.ValueStringPointer(),
		Description: data.Description.ValueStringPointer(),
		Type:        data.ComponentType.ValueStringPointer(),
		Config: &monad.SecretProcessesorOutputConfig{
			Settings: &monad.SecretProcessesorOutputConfigSettings{
				MapmapOfStringAny: &settings,
			},
			Secrets: &monad.SecretProcessesorOutputConfigSecrets{
				MapmapOfStringAny: &sendSecrets,
			},
		},
	}

	updated, monadResp, err := r.client.OrganizationOutputsAPI.
		ReplaceOutput(
			ctx,
			r.client.OrganizationID,
			data.ID.ValueString(),
		).
		ReplaceOutputRequest(monad.RoutesV2PutOutputRequestAsReplaceOutputRequest(&request)).
		Execute()
	if err != nil {
		resp.Diagnostics.AddError(
			"Client Error",
			fmt.Sprintf(
				"Unable to update output, got error: %s. Response: %s",
				err,
				getResponseBody(monadResp),
			),
		)
		return
	}

	// Only now that the component update has succeeded, update in place the
	// secrets it reuses, so a rejected update never changes a secret.
	resp.Diagnostics.Append(applyInPlaceSecretUpdates(ctx, r.client, "output", secretUpdates)...)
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
		resp.Diagnostics.AddError("Failed to fingerprint output secrets", err.Error())
		return
	}
	resp.Diagnostics.Append(writeInlineSlots(ctx, resp.Private, secrets)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Trace(ctx, "updated a output resource")

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *ResourceOutput) ModifyPlan(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
) {
	if r.client == nil {
		return
	}
	modifyConnectorPlanForSecrets(ctx, r.client.OrganizationID, req, resp)
}

func (r *ResourceOutput) Delete(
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

	_, monadResp, err := r.client.OrganizationOutputsAPI.
		DeleteOrganizationOutput(
			ctx,
			r.client.OrganizationID,
			data.ID.ValueString(),
		).
		Execute()
	if err != nil {
		resp.Diagnostics.AddError(
			"Client Error",
			fmt.Sprintf(
				"Unable to delete output, got error: %s. Response: %s",
				err,
				getResponseBody(monadResp),
			),
		)
		return
	}
}

func (r *ResourceOutput) ImportState(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// listForAdopt is the adoptLister for outputs.
func (r *ResourceOutput) listForAdopt(ctx context.Context, limit, offset int32) ([]adoptCandidate, *int32, *http.Response, error) {
	page, httpResp, err := r.client.OrganizationOutputsAPI.ListOrganizationOutputs(ctx, r.client.OrganizationID).
		Limit(limit).Offset(offset).Execute()
	if err != nil || page == nil {
		return nil, nil, httpResp, err
	}
	out := make([]adoptCandidate, 0, len(page.Outputs))
	for _, it := range page.Outputs {
		out = append(out, adoptCandidate{ID: it.Id, Name: it.Name, Type: it.Type, CreatedAt: it.CreatedAt})
	}
	total, _ := page.Pagination.GetTotalOk()
	return out, total, httpResp, nil
}
