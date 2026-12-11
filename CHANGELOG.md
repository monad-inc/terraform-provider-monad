# Changelog

All notable changes to this provider are documented here. This project adheres
to [Semantic Versioning](https://semver.org/). While the provider is pre-1.0,
breaking changes are released as minor version bumps.

## Unreleased

### Fixed

- **Re-sending an inline secret on a connector no longer fails with `409
  Conflict`.** The API creates every inline secret (`{ name, value,
  description }`) as a new secret and refuses an existing name, so updating a
  `monad_input`, `monad_output` or `monad_enrichment` that kept an inline
  secret's name failed with "secrets with this name already exists". That
  covered the one-time update after `terraform import` and any value change
  that kept the name. On update, the provider now updates the secret the slot
  already references, in place, when its name matches, and sends a reference
  to it. The secret is only written when the configured secrets change: an
  apply that changes only other attributes sends the existing reference and
  leaves the secret untouched, so it never undoes a rotation made outside
  Terraform. The secret is updated only after the connector update succeeds,
  so an update the API rejects leaves the secret unchanged; if the secret
  update itself fails, the apply reports it and the next apply retries it. A
  new name still creates a new secret. A name that belongs to a secret
  the component does not reference is still refused by the API. The provider
  also refuses to update a secret this component did not create inline: it
  records in private state which slots it last sent inline, so switching a
  slot from an `{ id }` reference to an inline secret with the referenced
  secret's name fails with an error instead of overwriting a secret managed
  elsewhere. After an import, or on state last written by an older provider
  version, there is no record yet, so a same-name secret that other components
  also use is refused until it is referenced by `{ id }`; the first successful
  apply writes the record. When an updated secret is also used by other
  components, the apply warns and names them. (ENG-11264)

## 0.6.0

### Added

- **`monad_organization` resource.** Manages a sub-organization of the
  provider's organization: `name`, `friendly_name` and `description`, with
  `slug`, `parent_organization_id` and `billing_account_id` computed.
  `deletion_protection` defaults to `true` and refuses, at plan time, any plan
  that would destroy or replace the sub-organization. Pair it with an aliased
  provider whose `organization_id` is the sub-organization's `id` to manage
  resources inside it. Data sources on that alias need `depends_on` the
  sub-organization for the apply that creates it, since Terraform reads them
  during plan, before the `id` is known.
- **`monad_storage_cost_rates` resource (PRO-717).** Sets the organization's
  $/GB storage cost rates: per storage type (`costs`) and per output
  (`output_costs`). A singleton that manages only the types and outputs it
  declares. The API cannot delete a storage type's rate, so removing one (or
  destroying the resource) sets it to `0`: the same cost as never set, though
  the Storage Costs view then shows the type as priced at `0` rather than
  unpriced (`----`). Per-output rates are deleted. Prices are checked against the API's 0–1000 range at plan
  time.
- **Read-only `created_at`, `updated_at` and `managed_by` on every resource
  (ENG-11406)** — the API's bookkeeping fields, populated on create, read and
  import (`monad_secret`, `monad_sso_connection`, `monad_api_key`,
  `monad_role` and `monad_organization` have no `managed_by`;
  `monad_storage_cost_rates` has none of the three, since the API's cost
  settings carry no timestamps).
  `updated_at` shows as `(known after apply)` whenever a resource has other
  changes, including a change to a write-only secret alone (rotating a
  `monad_secret` value or a connector's `config.secrets`, or the first apply
  after importing a connector with secrets), because every write moves it;
  the other two keep their value.
  Existing state fills them in on the next refresh without a diff.
- **`monad_sso_connection` resource.** Manages a SAML SSO connection: `name`,
  `description`, `email_domains`, `public_name`, `session_timeout_minutes`
  and a `saml` block (`entity_id`, `metadata_url`). The connection holds no
  secrets; Monad reads the IdP certificate from the metadata URL.
  `email_domains` and `saml.entity_id` cannot be changed by the API, so a
  change to either on an existing connection fails the plan. The provider
  never replaces a connection, because deleting one deletes the users, roles
  and sessions bound to it.
  The resource page recommends `lifecycle { prevent_destroy = true }` to
  guard against `terraform destroy` and removal from configuration.
- `monad_pipeline`: `nodes.enabled` and `edges.disabled`. Omitted means enabled,
  as before. A toggle made outside Terraform now shows as drift on the next
  plan, and applying returns the node or edge to the configured state; declare
  `enabled = false` / `disabled = true` to keep it disabled. (Unlike the
  pipeline-level `enabled`, these can't adopt the server value when omitted:
  they sit inside set blocks, where a computed attribute would plan as
  unknown on every element.)
- `monad_alert_rule`: `invert_selection`, default `false`, refreshed on read.
- `monad_pipeline`: edge-condition **groups** (ENG-11405). An element of
  `edges.condition.conditions` can now set `operator` and nested `conditions`
  instead of `type_id` and `config`, so `and(or(a, b), c)` can be written and
  imported. Before, the provider modelled one level only: a group created in
  the UI or API read back as an empty rule, and `terraform import
  -generate-config-out` emitted config that failed with `Missing condition
  type_id`. The API caps conditions at three levels (edge operator, group,
  rules), so a group holds rules, not other groups. Additive: existing
  configurations and state are unchanged.
- **`monad_api_key` resource (PRO-713).** Create, rename, rotate, import and
  delete organization API keys. The token is returned by the API only at
  create and regenerate, so it is a sensitive attribute stored in state.
  Changing `expiration_time` regenerates the key in place (same id, new token,
  old token revoked); changing `role_id` replaces it. An `expiration_time`
  known only at apply, such as one derived from `time_rotating`, plans the
  token as known after apply. A create that times out and is adopted is
  regenerated immediately so state holds a usable token.
- **`monad_role` resource and `monad_role` / `monad_permissions` data sources
  (PRO-714).** `monad_role` manages a custom role, with permissions written as
  slugs (`pipeline:read`) and resolved to the catalog's IDs; an unknown slug
  fails at plan time with the valid list. At least one permission is required,
  because the API cannot remove a role's last one. The built-in roles are
  protected by the API, so `terraform import` refuses them; the `monad_role`
  data source looks any role up by name instead, so `monad_api_key.role_id` no
  longer needs a hard-coded UUID. `monad_permissions` lists the catalog.
  These are the provider's first data sources.
- **Lookup data sources for existing objects (PRO-719):** `monad_input`,
  `monad_output`, `monad_transform`, `monad_enrichment`, `monad_pipeline` and
  `monad_secret`, by `id` or exact `name`, so a configuration can reference an
  object managed elsewhere without pasting its UUID. Components also expose
  `pipeline_ids` (the pipelines that use them); pipelines expose `enabled`.
  The secret data source returns metadata only, never the value.
- **Type-catalog data sources (PRO-718):** `monad_input_type`,
  `monad_output_type`, `monad_enrichment_type`, `monad_transform_type` and
  `monad_alert_rule_type` describe a type's configuration schema from the API
  (every field's path, type, `item_type`, `sub_type`, required flag, default
  and allowed values;
  nested and `one_of` fields flattened to dotted paths, plus the raw
  `schema_json`). `monad_community_transform` reads a community transform
  whose `config` can be passed straight to `monad_transform`.

### Fixed

- **A provider whose configuration is unknown at plan time no longer fails.**
  An aliased provider with `organization_id = monad_organization.x.id` (or any
  other value known only after apply) failed with "Unable to find organization
  ID". The provider now defers connecting until the values are known, so a
  sub-organization and the resources inside it can be created in one apply.
- **Applying a pipeline no longer silently re-enables nodes and edges
  disabled in the UI, and applying an alert rule no longer resets
  `invert_selection` (ENG-11404).** The update requests replace the whole node
  and edge sets and the whole alert rule, and the provider did not model these
  three fields, so it sent every node as enabled, every edge as not disabled,
  and `invert_selection = false` on every apply. `plan` never showed the
  change. An exclude-list alert rule edited by any apply therefore started
  alerting on exactly the pipelines it was meant to skip.
- **Documentation: the S3 examples on the `monad_input` and `monad_secret`
  pages now apply.** The inline-secret input example omitted `compression` and
  `partition_format`, and the secret-reference output example also omitted
  `format_config`. The API now requires all of them, so copying either example
  failed with `400 Bad Request`.
- **Documentation: `monad_alert_rule` no longer presents
  `billing-metrics-cost-budget` as a type the provider can create.** A billing
  account can span several Monad organizations, but an API key is scoped to a
  single organization, so the Monad API refuses billing operations from API
  keys. The provider authenticates with an API key, so creating a billing alert
  rule always failed with `400 Bad Request`. The page now says so, and the
  "Organization spend" example is removed. Create billing alert rules in the
  Monad UI.

### Changed

- **`monad_alert_rule` rejects `billing-metrics-cost-budget` at validate time.**
  `terraform validate` and `terraform plan` now report "Billing alert rules
  cannot be managed with Terraform" on the `type` attribute, instead of the
  plan succeeding and the apply failing with `400 Bad Request`. A `type` that
  is unknown until apply is still left to the API. Such a rule could never be
  created with this provider. If you imported one that was created in the UI,
  remove it from your configuration and run
  `terraform state rm monad_alert_rule.<name>`; the rule stays in Monad.

## 0.5.2

### Fixed

- **A create that outlives its timeout no longer orphans the object on any
  resource.** 0.5.0 added adopt-after-timeout to `monad_pipeline` only; the
  other six resources (`monad_input`, `monad_output`, `monad_enrichment`,
  `monad_transform`, `monad_alert_rule`, `monad_secret`) still reported a
  timed-out create as failed while the API finished it, leaving the object on
  the server but out of state so the next apply tried to create it again. All
  seven now share one recovery path: on a timeout the provider polls the
  organization's list for up to two minutes for an object with the same name
  (and `type`, for connectors and alert rules) created since the request
  started, adopts exactly one match into state with a warning, reports zero as
  "not created, safe to retry", and names the candidate ids and asks for
  `terraform import` when there are several. `monad_secret` matches by name
  regardless of age, because its create upserts by name. (ENG-10511)
- **`config.secrets_hash` no longer turns into "known after apply" on
  unrelated changes.** On `monad_input`, `monad_output` and
  `monad_enrichment` the hash had no `UseStateForUnknown`, so any other diff
  (a settings edit, or the `timeouts` block after `terraform import`) showed
  it as recomputed, and an imported connector with no secrets planned a
  pointless update. The stored hash is now kept unless the secrets actually
  change. Secrets that are unknown until apply (derived from another
  resource) now always plan an update: previously a wholly unknown value
  hashed as "no secrets", and a partly unknown one was skipped with a
  warning, so the rotation could be missed. (ENG-10511)

## 0.5.1

Never tagged. These changes first ship in 0.5.2; there is no 0.5.1 release.

### Changed

- **`base_url` now defaults to `https://app.monad.com`.** With neither
  `base_url` nor `MONAD_BASE_URL` set, the provider targeted
  `https://beta.monad.com`, a legacy hostname that now only answers with a
  `308` redirect to `https://app.monad.com`. Every API call made an extra
  round trip, and the provider depended on that redirect staying in place.
  It now targets `https://app.monad.com` directly. No configuration change is
  needed: a configuration that omitted `base_url` already reached
  `app.monad.com` through the redirect, and one that sets it is unaffected.
- **Documentation: the version-pin advice pins a minor series.** The index
  page said "pin to a minor series" but showed `version = "~> 0.4"`, which
  accepts every later 0.x release, including breaking ones. It now shows
  `~> 0.5.0` (0.5.x patches only).
- **Documentation: connector versions.** The index page now says what
  happens to a connector's version, which the provider has no argument for:
  a create gets the connector type's latest version, a version pinned
  outside Terraform is kept across updates and import, and a re-create gets
  the latest again.
- **Documentation: `settings` / `config` / `rule_config` values are written as
  plain HCL objects.** The registry pages and every example wrapped them in
  `jsondecode(jsonencode({ ... }))` and described that as required when the
  object "mixes value types" or "must be `{}`". Neither is true: for a literal
  the wrapper is a no-op (Terraform produces the same object/tuple type either
  way), and it has a cost — a single sensitive value inside makes the whole
  object `(sensitive value)` in the plan. The pages now say when the wrapper
  is actually useful (flattening a set or map that arrives from a typed
  variable or another resource's attribute into JSON arrays and objects) and
  the examples use plain literals. The `monad_alert_rule.rule_config` schema
  description drops the same advice.

## 0.5.0

### Added

- **`request_timeout` provider attribute** (also `MONAD_REQUEST_TIMEOUT`). The
  per-request HTTP budget was a fixed 60 s with no way to change it. It now
  defaults to **5 minutes** and accepts any positive Go duration (`"90s"`,
  `"10m"`). It applies to every API call that does not carry its own
  deadline.
- **`timeouts { create, read, update, delete }` block on every resource**
  (`monad_input`, `monad_output`, `monad_enrichment`, `monad_transform`,
  `monad_pipeline`, `monad_secret`, `monad_alert_rule`), the standard
  Terraform way to give one slow operation more time. Each operation runs
  under its own deadline; unset entries fall back to `request_timeout`, and a
  per-resource value may exceed the provider default.
- **`schema_detection_spec` block on `monad_pipeline` edges** (`enabled`,
  `disable_alerting`), so schema drift detection (RFC 0014) can be managed as
  code and shows up as an ordinary plan diff. The provider never sent the
  field before, so every pipeline-touching apply silently reset detection to
  off and discarded the learned schema (ENG-9547). **Omitting the block still
  means off** — the API rebuilds edges from the request on every save — so
  declare it on each edge where detection should stay on; detection switched
  on outside Terraform now appears in the next plan as the block being
  removed, instead of vanishing without a trace.

### Fixed

- **A `monad_pipeline` create that outlives the request timeout no longer
  leaves the pipeline on the server but missing from state.** Pipeline
  creation is serialized on the API side, so a burst of concurrent creates
  (Terraform's default `-parallelism=10`) pushes the tail past the client
  budget; the provider reported `Client.Timeout exceeded`, Terraform recorded
  the resource as failed, the API finished creating it anyway, and the next
  apply created a duplicate (reproduced: 4 of 7 pipelines timed out, 2 of them
  existed afterwards). On a timeout the provider now polls the org's pipelines
  for up to two minutes for a same-named pipeline created since the request
  started and, when exactly one exists, adopts it into state with a warning.
  Zero matches is reported as "not created, safe to retry"; several matches
  name the candidate ids and ask for `terraform import` rather than guessing.
  (ENG-10257)

### Changed

- **Registry documentation rewritten in the style of the hashicorp/aws provider
  docs** (ENG-10572). Every resource page now has a description of what the
  resource is and does, an Example Usage section with named examples covering
  the ways the resource can be declared, an Argument Reference split into
  required and optional arguments with a subsection per nested block or complex
  argument (`config`, `nodes`, `edges` and each condition level, `rule_config`
  per alert type), an Attribute Reference with an inputs/outputs direction
  table, and an Import section showing both the `import` block and the CLI
  form. The provider index page documents authentication, environment
  variables, the Terraform 1.11 floor and the shared connector `config` shape.
  Pages are generated from `templates/` and `examples/resources/`;
  `scripts/check-doc-attributes.sh` fails the build when a schema attribute is
  missing from its template. No provider behaviour changes.
- Go SDK pin advanced to the 2026-09-11 generated client
  (`schema_detection_spec.disable_alerting` was missing from the July client).

## 0.4.1

### Fixed

- **`monad_secret` no longer fails every apply after the first with
  `Provider produced inconsistent result after apply` (`.description: was null,
  but now cty.StringVal("")`).** The API echoes an unset description as `""`,
  and Read stored that verbatim, so a secret declared without `description`
  showed a spurious update on the next plan; Update then copied the API's `""`
  back into state, which Terraform rejected. The error aborted the run and
  blocked every resource referencing the secret. Read now maps an API `""` to
  null when the configuration omits `description`, and keeps `""` when the
  configuration says `description = ""` — so the documented workaround stays
  stable and can be removed at leisure. Update keeps the planned
  `name`/`description` instead of the response's. (ENG-9867)

  The same `""`-vs-null reconciliation now applies to `description` on
  `monad_input`, `monad_output`, `monad_enrichment`, `monad_transform` and
  `monad_pipeline`, which mapped `""` to null unconditionally and so would have
  churned on an explicit `description = ""`.

- **Removing `description` from a `monad_secret` now clears it on the server.**
  The API preserves an omitted description on update, and the provider omitted
  it when the attribute was null, so the old text survived and every later plan
  showed the same `-> null` diff. Update now sends an explicit `""`.

- **Changing only `monad_secret.value` now updates the secret.** `value` is
  write-only, so it is null in state and in the plan and could not produce a
  diff on its own — a value-only change planned as `No changes` and Update never
  ran. When Update did run (for a name or description change) it read `value`
  from the plan, where a write-only value is always null, so the API received an
  empty value and kept the old ciphertext while the provider recorded the hash
  of `""`. The resource now has a `ModifyPlan` that fingerprints the configured
  value and, when it differs from the stored `value_hash`, marks the hash unknown
  so Update runs; Update reads `value` from the configuration. `value_hash`
  gained `UseStateForUnknown`, so an unchanged value no longer shows
  `(known after apply)` on unrelated updates. (ENG-9235)

  Secrets last applied with 0.4.0 or earlier carry a `value_hash` of the empty
  string; the first plan on this version shows a one-time `value_hash` update
  that re-sends the configured value and records the correct hash. After
  `terraform import` of a `monad_secret` the first plan is the same one-time
  update — the API never returns secret material, so the provider cannot confirm
  the imported secret already holds the configured value.

## 0.4.0

Contains two breaking changes (edge condition `config.value`, and `nodes` /
`edges` becoming sets) — see below. It fixes conditional edge routing, which did
not work through Terraform for any rule that compares a value; makes pipeline
node/edge order stop being load-bearing, which resolves the `terraform import`
plan-diff saga for good; and modernizes the generated SDK the provider is built
on.

### Fixed

- **Edge conditions that compare values now work.** The provider serialized every
  condition leaf as `{key, value, rate}` regardless of `type_id`, with `value`
  always a JSON array. The API's rules expect different shapes, so 9 of the 11
  rules routed **zero records** — and nothing errored at plan, at apply, or at
  runtime. On a routing fork that is data loss with a green check. Only
  `key_exists` and `is_empty` worked, because they read `key` alone. (ENG-9546)

  Each leaf is now serialized from the API's rule catalogue: only the fields that
  rule reads, and only when set.

- **`terraform import` of a `monad_pipeline` no longer produces
  `Provider produced invalid plan`.** Importing a pipeline whose edges carry a
  `name` or a nested `condition.conditions` block left state that Terraform
  rejected: the next `plan` failed with one error per mismatched attribute, and
  `destroy` was blocked with the same errors until the pipeline was removed
  from state by hand. (ENG-9572)

  Cause: the order-insensitive plan modifiers added in 0.3.0 set the planned
  value to the prior state whenever state and config held the same `nodes` /
  `edges` set in a different order. Terraform requires a plan-known attribute
  to equal the config value at the **same index**, so pinning the plan to state
  order made every position where the two orders disagreed an invalid plan.
  After import — the case the modifiers were written for — state carries API
  order while config carries the authored order, so they disagree by
  construction. The `nodes` modifier had the same defect; it stayed latent only
  because imported node order happened to match config order in practice.

  Both modifiers are removed. They cannot be repaired: for a List, when config
  order and state order differ, no single plan can be element-wise equal to
  config **and** equal to state.

### Added

- **New resource `monad_alert_rule`** — manage alert rules as code alongside
  pipelines, closing the gap where a pipeline could be fully GitOps-managed but
  the alerting that watches it could not (it was clicked into the UI or POSTed by
  hand, and silently lost on a rebuild). Supports create / read / update /
  destroy / import. `type` is immutable and carries `RequiresReplace`; `rule_config`
  is a free-form dynamic/JSON value (each alert type has its own settings schema,
  validated by the API on write, exactly like `monad_transform.config`); update is
  a full replace, so the provider always sends the complete desired state;
  `pipeline_ids` is optional, so org-level alert types with no pipeline are valid.
  (ENG-9549)
- **The full condition rule vocabulary** on `edges.condition.conditions.config`:
  `values` (for `equals_any`), `pattern` (`matches_regex`), `percent` (`sample`),
  and the modifier flags `not` (every rule except `sample`), `case_insensitive`
  (the five string rules), `raw` (`contains`), and `null` / `whitespace_string`
  (`is_empty`). Previously none of these could be expressed at all.
- **Plan-time validation of each condition leaf.** A leaf missing a field its
  rule requires, or setting one the rule ignores, is now an error at `plan` with
  the offending block's path — instead of a pipeline that applies cleanly and
  silently routes nothing. An unrecognized `type_id` warns rather than errors, so
  a rule newly shipped by the API does not break an existing configuration.

  This validates the provider's own serialization contract — the fields the
  provider would otherwise drop before the request reaches the API — not the
  pipeline graph, whose topology rules (cycles, node in-degree, root type, node
  and slug limits) remain the API's responsibility.

### Changed (BREAKING)

- **`edges.condition.conditions.config.value` is now a string, not a list of
  strings.**

  **Migration:**
  - Single-value rules (`equals`, `contains`, `starts_with`, `ends_with`,
    `greater_than`, `less_than`) take a scalar: `value = ["hot"]` → `value = "hot"`.
    Numeric rules accept a numeric string, e.g. `value = "100"`.
  - Matching several values is `equals_any` with the new attribute:
    `value = ["hot", "warm"]` → `type_id = "equals_any"`, `values = ["hot", "warm"]`.
  - State migrates automatically (schema version 0 → 1): the old `value` list is
    moved to `values` and `value` is left null. Configuration must still be
    updated by hand, and the first plan will show that as a diff.

  Every configuration this breaks is one that was already silently routing
  nothing, so the failure surfaces as an error where it used to be invisible.

- **`nodes` and `edges` are now sets, not lists.** Pipeline topology is a graph:
  a node is identified by its slug, an edge by its `from`/`to` pair, and the
  position of either in the HCL file carries no meaning. Modelling them as lists
  made index load-bearing, which is what produced the `terraform import` plan
  diff (a list forces state's API order and config's authored order to disagree
  by index) and then the `Provider produced invalid plan` error when 0.3.0 tried
  to hide that. Sets remove the dilemma: Terraform compares them by element
  value, not index, so reordering is not a diff and import is followed by a clean
  plan — no normalizing apply, no invalid plan, no order-rewriting plan modifier.

  **Migration:**
  - **No configuration change is required, and no re-import.** State migrates
    automatically (schema version 1 → 2): the stored `nodes` / `edges` lists are
    re-encoded as sets. Reordering the blocks in HCL no longer shows a diff.
  - **Positional references stop working.** A set element cannot be addressed by
    index, so any expression like `monad_pipeline.x.edges[0]` must be rewritten
    to select by value (e.g. a `for`/`one()` expression keyed on
    `to_node_instance_slug`). Most configurations use neither.
  - **Duplicate edges are unexpressible.** Two edges identical in every attribute
    collapse into a single set element. This is not a real limitation — a node
    has exactly one incoming edge, so a `from`/`to` pair is unique and the API
    rejects a duplicate anyway — but it is now enforced by the schema.

### Changed

- **The `terraform import` plan diff is gone.** Importing a `monad_pipeline` —
  including one with named or conditional edges — is now followed by a clean
  `No changes` plan. This supersedes the 0.3.x behavior, where an imported
  pipeline showed a one-time `nodes` / `edges` reorder diff (0.3.1, after the
  ENG-9572 revert) or failed with an invalid plan (0.3.0). The set migration
  above is what removes it; the order-insensitive plan modifiers those releases
  relied on are gone and are not needed.
- **Modernized the generated Monad Go SDK pin** from `v0.0.0-20250711173942`
  (2025-07-11) to `v0.0.0-20260710180932` (2026-07-10). The old pin predated
  the API's operation-id sweep, so every SDK call site used a path-derived name
  (`V2OrganizationIdPipelinesPost`) that no longer exists. Call sites now use
  the operation-id names (`CreatePipeline`, `GetPipelineConfig`,
  `ReplaceInput`, …). Every rename was checked against the new SDK's path and
  HTTP verb so each call still targets the same endpoint and API version it did
  before.
- **Outputs now send the canonical `type` field.** `RoutesV2CreateOutputRequest`
  / `RoutesV2PutOutputRequest` renamed `output_type` to `type`. The API still
  accepts `output_type` as a deprecated alias, so this is not a behavior change
  today, but the provider now sends the documented field rather than the
  transitional one.
- **Pipeline Read now calls `GetPipelineConfig`.** In the new SDK, `GetPipeline`
  is the v1 endpoint and returns pipeline metadata with no nodes or edges;
  `GetPipelineConfig` is the v2 endpoint the provider was already calling. The
  URL and response shape are unchanged from before this bump.
- **Edge conditions use the SDK's recursive `ModelsConditionEvaluatable`**,
  which replaced the two-level `ModelsPipelineEdgeConditions` /
  `ModelsPipelineEdgeCondition` pair. The emitted JSON is unchanged
  (`operator`, `conditions[]`, `type_id`, `config`).

### Deprecated

- **`config.rate` / the `sample_rate` rule.** It predates `sample`, is not in the
  API's published rule catalogue, and is not surfaced in the Monad UI. It still
  works and is still sent; use `type_id = "sample"` with `percent` instead.

### Known issues

- The SDK pin is deliberately **not** the SDK's `main`. As of the 2026-08-07
  regeneration, the connector settings `oneOf` lost its free-form
  `MapmapOfStringAny` variant and enumerates only concrete per-connector types,
  which would make the provider unable to send arbitrary `config.settings` —
  the mechanism the Dynamic `settings`/`config` attributes depend on. The
  2026-07-10 pin is the newest commit that keeps that variant. (ENG-9585)

## 0.3.1

No breaking changes. A documentation-only patch: corrects resource schema
descriptions that were wrong from copy-paste, and regenerates the registry
resource pages so their titles use the canonical provider name.

### Fixed

- **`monad_transform` was described as "Monad Secret".** The resource's
  `MarkdownDescription` had been copy-pasted from `monad_secret`, so both the
  provider schema and the published registry page for `monad_transform`
  announced it as a secret. It now reads "Monad Transform".
- **`id` on `monad_input` / `monad_output` was described as "Monad
  ConnectorIdentifier".** Corrected to "Connector identifier".

### Changed

- Registry resource pages regenerated so `page_title` uses the canonical
  provider name, and the `id` attribute descriptions above are reflected in
  `docs/resources/`.

No provider behaviour changes in this release — schema descriptions and
generated docs only. Practitioners upgrading from 0.3.0 need no configuration
changes and will see no plan diff.

## 0.3.0

No breaking changes. Resolves the `monad_pipeline` import issue listed under
0.2.0's known issues, and makes the provider recover on its own from resources
deleted outside Terraform.

### Fixed

- **Out-of-band deletion no longer wedges `plan`/`apply`.** Every resource's
  `Read` (`monad_pipeline`, `monad_input`, `monad_output`, `monad_transform`,
  `monad_enrichment`, `monad_secret`) previously treated a failed lookup as a
  fatal `Client Error`, so a resource deleted outside Terraform left the
  configuration permanently stuck on refresh until a manual
  `terraform state rm`. Read now drops the resource from state when the API
  reports it is gone, and the next plan recreates it. (ENG-9259)

  Not-found is detected from either a real `404`/`410` **or** the legacy
  Monad API response of `500` with the body
  `An item of this type does not exist.` Both are accepted, so self-heal works
  against instances that predate the API's 404 fix as well as current ones.
  (ENG-9258)
- **`monad_pipeline` import: clean first plan.** After `terraform import`, the
  first `plan` no longer reports a spurious change from reordered `nodes`/
  `edges` or from `enabled`. Read cannot see the practitioner's HCL on import,
  so it could not reconstruct the authored ordering. `nodes` and `edges` now
  use order-insensitive plan modifiers that keep the prior state when the
  configured set matches in a different order — a genuine add, remove or edit
  still diffs. (ENG-9221)
- **`monad_transform` import: clean first plan.** After `terraform import`, the
  first `plan` no longer adds `+ description = ""` to every operation in the
  Dynamic `config`. The API omits empty-string operation fields that the HCL
  carries explicitly, and Read adopted the API value verbatim when prior state
  was null. The `config` attribute now keeps the state value when it is
  semantically equal to the configuration, using the same `pruneEmpty`-based
  comparison Read already applies. (ENG-9263)

### Changed

- **`monad_pipeline.enabled` is now `Optional + Computed`** (with
  `UseStateForUnknown`) and is populated from the API in Create, Update and
  Read. This replaces the previous null-preservation reconcile, which could not
  cover import because prior state is null there.

  No configuration change is required. The practical difference is that when
  `enabled` is omitted from the configuration the provider now adopts the
  server's value instead of treating the attribute as unset — which is what
  makes an imported, otherwise-unchanged pipeline plan clean.

## 0.2.0

Contains a breaking change (write-only `config.secrets`) — see below.

### Fixed

- **All resources: `Provider produced inconsistent result after apply`.**
  Create/Update now treat the API response as authoritative only for the
  computed `id` and preserve every plan-known value (config/settings, nodes,
  edges, name, description). A practitioner's `jsondecode` produces a `tuple`
  whose cty type differed from the API-derived value, tripping Terraform's
  apply-consistency check. (ENG-9129)
- **`monad_output`: `description` null/`""` inconsistency** for description-less
  resources (e.g. a `dev-null` sink).
- **Read no longer causes perpetual diffs.** Read refreshes for drift again but
  reconciles at the comparison layer — settings/config (Dynamic) and pipeline
  nodes/edges are compared to prior state as normalized JSON and the prior
  value is kept when semantically equal, so cty-type churn and server-populated
  fields (generated node slugs, echoed edge name/description, omitted empty
  values) no longer read as drift.
- **`terraform import` restored.** With Read refreshing again, imported
  resources populate correctly instead of landing with null config.

### Added

- **`config.secrets_hash`** (computed) on `monad_input`, `monad_output`, and
  `monad_enrichment` — an HMAC fingerprint of the write-only `secrets` used to
  detect rotation.

### Changed (BREAKING)

- **`config.secrets` is now write-only** (`WriteOnly` + `Sensitive`) on
  `monad_input`, `monad_output`, and `monad_enrichment`. The value is sent to
  the Monad API but **no longer stored in Terraform state**.

  **Migration:**
  - No configuration change is required for the common case. On the first
    `plan`/`apply` after upgrading, the provider nulls the previously-stored
    secret material out of state automatically (the Terraform framework
    enforces that write-only values are null in state). Re-running `apply`
    repopulates `secrets_hash`.
  - Secrets must be supplied as a **structured value**, not a raw string:
    either a new secret `{ value = "...", name = "...", description = "..." }`
    (all three non-empty) or a reference to an existing secret `{ id = "..." }`.
    A bare string now errors at apply.
  - Because secrets are write-only, they are never read back; rotation is
    detected via `secrets_hash`. Changing the configured secret triggers an
    update; an unchanged secret is a no-op.

### Known issues

- **`monad_pipeline` import** populates correctly but the first `plan` after
  import may show a one-time diff (edge ordering and `enabled`) because Read
  cannot see the practitioner's HCL config on import. A single `apply`
  normalizes it; stable thereafter. (ENG-9221)
