# Publishing to the OpenTofu registry

Four steps. Two of them can only be done by a human with the signing key, and
that is deliberate — a provider the registry vouches for should not be signable
by whoever happens to have CI access.

## 1. Make your org membership public

The registry validates a GPG key submission by checking that the submitter is a
**public** member of the organization the provider belongs to, and **only an
author may submit a key** — never a third party.

```bash
gh api -X PUT orgs/kuberly/public_members/$(gh api user --jq .login)
gh api orgs/kuberly/public_members/$(gh api user --jq .login) --silent && echo public
```

Skip this and the key submission fails validation with nothing wrong in the
repository itself, which is a confusing place to lose an afternoon.

## 2. Create the signing key and give CI the private half

Generate it where the private key will live — your machine — not in CI, and not
in an agent session.

```bash
gpg --full-generate-key          # RSA 4096; a long expiry, or none
gpg --list-secret-keys --keyid-format=long   # note the fingerprint

REPO=kuberly/terraform-provider-awssignin
gpg --armor --export-secret-keys <FINGERPRINT> | gh secret set GPG_PRIVATE_KEY -R "$REPO"
gh secret set PASSPHRASE -R "$REPO"          # the passphrase you just chose
```

The workflow derives `GPG_FINGERPRINT` from the imported key rather than taking
it as a second secret: a fingerprint that disagrees with the key produces a
release whose signature the registry cannot verify, and that failure surfaces at
someone else's `tofu init`, not here.

## 3. Tag a release

```bash
git tag v1.0.0
git push origin v1.0.0
```

The workflow runs `go vet` and `go test` before signing anything, then GoReleaser
builds linux/darwin/windows × amd64/arm64, and publishes:

- `terraform-provider-awssignin_1.0.0_<os>_<arch>.zip` for each platform
- `terraform-provider-awssignin_1.0.0_SHA256SUMS`
- `terraform-provider-awssignin_1.0.0_SHA256SUMS.sig`

Confirm the three artifact kinds exist before moving on:

```bash
gh release view v1.0.0 -R kuberly/terraform-provider-awssignin --json assets \
  --jq '.assets[].name'
```

## 4. Submit to the registry

Open an issue on [`opentofu/registry`](https://github.com/opentofu/registry) with
the provider issue template, naming `kuberly/terraform-provider-awssignin`, and a
second one with the GPG **public** key:

```bash
gpg --armor --export <FINGERPRINT>
```

Automation validates the submission and opens a pull request; maintainers merge
it once it matches the inclusion policy. After that the source resolves normally:

```hcl
terraform {
  required_providers {
    awssignin = {
      source  = "kuberly/awssignin"
      version = "~> 1.0"
    }
  }
}
```

## Until then: the filesystem mirror

Publishing is not a prerequisite for using this. `make install` lays the binary
out in the unpacked mirror layout, and a `provider_installation` block points
OpenTofu at it — see [README](./README.md). That is also the fallback if the
registry submission stalls: bake the same layout into the runner image and
nothing else changes.

## The Terraform registry

Separate submission, same artifacts. It signs in with GitHub, wants the repo
public and named `terraform-provider-*`, and takes the same GPG public key. Worth
doing only if something outside this estate runs Terraform rather than OpenTofu —
the artifacts already satisfy both.
