# Terraform Monad Provider

- Terraform: https://www.terraform.io
- Monad: https://monad.com
- Community: [Join #monad on Slack →](https://join.slack.com/t/monad-community/shared_invite/zt-2l1xvgdv8-JqfJgqHfQFPqRBQO4TdoYQ)

## Requirements

- [Terraform](https://www.terraform.io/downloads.html) 1.11 or later (write-only arguments)
- [Go](https://golang.org/doc/install) 1.23 or later (to build the provider plugin; see `go.mod`)

## Building The Provider

Clone repository to: `$GOPATH/src/github.com/monad-inc/terraform-provider-monad`

```sh
$ export GOPATH=$(go env GOPATH)
$ mkdir -p $GOPATH/src/github.com/monad-inc; cd $GOPATH/src/github.com/monad-inc
$ git clone git@github.com:monad-inc/terraform-provider-monad
```

Enter the provider directory and build the provider

```sh
$ cd $GOPATH/src/github.com/monad-inc/terraform-provider-monad
$ go build -o terraform-provider-monad
```

## Using the provider

If you're building the provider, follow the instructions to [install it as a plugin.](https://www.terraform.io/docs/plugins/basics.html#installing-a-plugin) After placing it into your plugins directory, run `terraform init` to initialize it.

Further [usage documentation is available on the Terraform website](https://registry.terraform.io/providers/monad-inc/monad/latest/docs).

## Developing the Provider

If you wish to work on the provider, you'll first need [Go](http://www.golang.org) installed on your machine (version 1.21+ is _required_). You'll also need to correctly setup a [GOPATH](http://golang.org/doc/code.html#GOPATH), as well as adding `$GOPATH/bin` to your `$PATH`.

To compile the provider, run `go build`. This will build the provider and put the provider binary in the current directory.

```sh
$ go build -o terraform-provider-monad
```

In order to test the provider, you can simply run `go test`.

```sh
$ go test ./...
```

### Development with Local Provider

To use the provider locally:

1. Build the provider: `go build -o terraform-provider-monad`
2. Create a `.terraformrc` file in your home directory:

```hcl
provider_installation {
  dev_overrides {
    "monad-inc/monad" = "/path/to/your/terraform-provider-monad"
  }

  direct {}
}
```

3. Use the provider in your Terraform configurations

### Using Task Runner

This project includes a Taskfile for common development tasks:

```sh
# Build the provider
$ task build

# Generate documentation
$ task generate

# Apply example configuration
$ task example-apply

# Destroy example configuration
$ task example-destroy
```

## Provider Configuration

```hcl
terraform {
  required_providers {
    monad = {
      source = "monad-inc/monad"
    }
  }
}

provider "monad" {
  base_url        = "https://app.monad.com"   # Optional; this is the default
  api_token       = var.monad_api_token       # Can use MONAD_API_TOKEN env var
  organization_id = var.organization_id       # Can use MONAD_ORGANIZATION_ID env var
  use_insecure    = false                     # Can use MONAD_USE_INSECURE env var
  request_timeout = "5m"                      # Can use MONAD_REQUEST_TIMEOUT env var
}
```

## Environment Variables

- `MONAD_BASE_URL` - Base URL for the Monad API
- `MONAD_API_TOKEN` - API token for authentication
- `MONAD_ORGANIZATION_ID` - Organization ID for all resources
- `MONAD_USE_INSECURE` - Skip TLS verification for Monad API. (Not recommended for production use)
- `MONAD_REQUEST_TIMEOUT` - Per-request timeout as a Go duration (default `5m`). Pipeline creation is slow under concurrency; raise this, or lower `terraform -parallelism`, if creates time out. Every resource also accepts a `timeouts { create = "10m" }` block to give a single operation more time

## Resources

Full reference documentation — what each resource is, worked examples, argument
and attribute references, and import syntax — is published on the
[Terraform Registry](https://registry.terraform.io/providers/monad-inc/monad/latest/docs)
and generated into [`docs/`](docs/) in this repo:

| Resource | Manages | Docs |
|----------|---------|------|
| `monad_input` | A source connector that pulls or receives records | [docs/resources/input.md](docs/resources/input.md) |
| `monad_transform` | An ordered list of operations applied to each record | [docs/resources/transform.md](docs/resources/transform.md) |
| `monad_enrichment` | A lookup that adds context to each record | [docs/resources/enrichment.md](docs/resources/enrichment.md) |
| `monad_output` | A destination connector | [docs/resources/output.md](docs/resources/output.md) |
| `monad_pipeline` | The graph of nodes and conditional edges connecting them | [docs/resources/pipeline.md](docs/resources/pipeline.md) |
| `monad_secret` | A credential that components reference by ID | [docs/resources/secret.md](docs/resources/secret.md) |
| `monad_alert_rule` | A rule that watches pipelines and raises alerts | [docs/resources/alert_rule.md](docs/resources/alert_rule.md) |
| `monad_organization` | A sub-organization of the provider's organization | [docs/resources/organization.md](docs/resources/organization.md) |
| `monad_storage_cost_rates` | The organization's $/GB storage cost rates | [docs/resources/storage_cost_rates.md](docs/resources/storage_cost_rates.md) |
| `monad_sso_connection` | A SAML single sign-on connection | [docs/resources/sso_connection.md](docs/resources/sso_connection.md) |
| `monad_api_key` | A token that authenticates API calls as one role | [docs/resources/api_key.md](docs/resources/api_key.md) |
| `monad_role` | A custom role: a named set of permissions | [docs/resources/role.md](docs/resources/role.md) |

| Data source | Reads | Docs |
|-------------|-------|------|
| `monad_role` | A role by name, including the built-in ones | [docs/data-sources/role.md](docs/data-sources/role.md) |
| `monad_permissions` | The permission catalog | [docs/data-sources/permissions.md](docs/data-sources/permissions.md) |
| `monad_input` | An existing input, by ID or name | [docs/data-sources/input.md](docs/data-sources/input.md) |
| `monad_output` | An existing output, by ID or name | [docs/data-sources/output.md](docs/data-sources/output.md) |
| `monad_transform` | An existing transform, by ID or name | [docs/data-sources/transform.md](docs/data-sources/transform.md) |
| `monad_enrichment` | An existing enrichment, by ID or name | [docs/data-sources/enrichment.md](docs/data-sources/enrichment.md) |
| `monad_pipeline` | An existing pipeline, by ID or name | [docs/data-sources/pipeline.md](docs/data-sources/pipeline.md) |
| `monad_secret` | An existing secret, by ID or name | [docs/data-sources/secret.md](docs/data-sources/secret.md) |
| `monad_input_type` | An input type's configuration schema | [docs/data-sources/input_type.md](docs/data-sources/input_type.md) |
| `monad_output_type` | An output type's configuration schema | [docs/data-sources/output_type.md](docs/data-sources/output_type.md) |
| `monad_enrichment_type` | An enrichment type's configuration schema | [docs/data-sources/enrichment_type.md](docs/data-sources/enrichment_type.md) |
| `monad_transform_type` | A transform operation's arguments | [docs/data-sources/transform_type.md](docs/data-sources/transform_type.md) |
| `monad_alert_rule_type` | An alert rule type's settings schema | [docs/data-sources/alert_rule_type.md](docs/data-sources/alert_rule_type.md) |
| `monad_community_transform` | A community transform, ready for `monad_transform` | [docs/data-sources/community_transform.md](docs/data-sources/community_transform.md) |

The pages are generated by `task generate` from `templates/` and `examples/` —
edit those, not `docs/`. See [`CLAUDE.md`](CLAUDE.md#docs-are-generated--from-hand-written-templates)
for the workflow and `scripts/check-doc-attributes.sh` for the schema-coverage check.
