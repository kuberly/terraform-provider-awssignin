# terraform-provider-awssignin

A Terraform/OpenTofu provider for the AWS Sign-In console-authorization API — the
control that gates **console sign-in** on network location.

It exists because nothing else covers this API: `hashicorp/aws` has no resource
for it, and there is no CloudFormation type for `awscc` to surface (both checked
2026-09-08). It wraps five operations from
`github.com/aws/aws-sdk-go-v2/service/signin` v1.9.0.

## Why this API is worth a provider

- It is the **only network control that works in an Organizations management
  account**. SCPs and RCPs are both exempt there — AWS states it plainly: "RCPs
  don't affect resources in the management account."
- It gates the console with **no VPN routing at all**, because sign-in is judged
  on the address the browser presents.
- A wrong value **locks every human out**, including the root user, which AWS
  blocks before the password prompt. That is exactly the class of change that
  belongs in a plan someone reads first, rather than in a shell command.

It does **not** cover programmatic access. AWS: these controls "do not apply to
programmatic access using access keys (AWS SDKs or API calls signed with SigV4)".

## Resources

| Resource | Purpose |
| --- | --- |
| `awssignin_permission_statement` | One statement of the account's Sign-In resource-based policy |
| `awssignin_console_authorization_configuration` | The switch that makes those statements enforce |
| `awssignin_resource_policy` (data) | The consolidated policy the service actually evaluates |

Statements are inert until the configuration resource exists. That two-step is
the API's own design, and the module exposes it as two flags so a perimeter can
be staged and reviewed before it bites.

```hcl
resource "awssignin_permission_statement" "office" {
  source_ip          = "203.0.113.0/24"
  excluded_principal = "arn:aws:iam::111122223333:role/BreakGlassRole"
}

resource "awssignin_console_authorization_configuration" "account" {
  target_id = "111122223333"
}
```

### Behaviours worth knowing before you use it

- **No in-place update.** `PutResourcePermissionStatement` always mints a new
  statement id, so every configurable attribute carries `RequiresReplace`. A unit
  test pins that: drop a `RequiresReplace` and the suite fails, because an edit
  would otherwise report success while changing nothing in the account.
- **Drift is visible.** `Read` pages `ListResourcePermissionStatements` and
  removes the resource from state when its id is gone, so a statement deleted out
  of band resurfaces as a plan rather than staying invisible. `condition_json`
  carries what the service actually stored.
- **Three checks run at plan time**, not apply: a statement that permits no
  network is an error; a VPC or endpoint without `requested_region` is an error
  (VPC ids are unique only per region); a statement with no `excluded_principal`
  is a warning naming the 72-hour Support recovery path.

## Building and installing

```bash
make test          # unit tests, including the schema and RequiresReplace pins
make install       # builds and lays out a filesystem mirror under ~/.terraform.d/plugins
```

Then point OpenTofu at the mirror:

```hcl
provider_installation {
  filesystem_mirror {
    path    = "/home/runner/.terraform.d/plugins"
    include = ["registry.opentofu.org/kuberly/awssignin"]
  }
  direct {
    exclude = ["registry.opentofu.org/kuberly/awssignin"]
  }
}
```

**A filesystem mirror, not `dev_overrides`.** Overrides cannot be used for apply,
and measured on 2026-09-08 they also fight the dependency lock file during plan:
OpenTofu asks for `tofu init`, which then cannot find the provider in any
registry. The mirror works for both, and it is the same mechanism the Kuberly
terragrunt runner needs.

## The open question: distribution

This repo can build the provider. It cannot yet make the Kuberly runner install
it — the runner image is not built here. Two ways to close that:

1. **Publish to the OpenTofu/Terraform registry** — a public repo, GPG-signed
   release artifacts, and release automation. Then `required_providers` resolves
   normally and nothing about the runner changes.
2. **Bake the mirror into the runner image** — the `make install` layout plus a
   `provider_installation` block in the image's CLI config.

Until one of those lands, this provider plans and applies from a workstation with
the mirror configured, and the Kuberly-driven path stays blocked.
