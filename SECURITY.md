# Security Policy

## What LocalCloud is, and is not

LocalCloud is a **test tool**. It runs cloud packs (emulated cloud services, such as the AWS pack) on this
machine, in a kind cluster or in docker, so that code written for a cloud runs on a laptop or in CI without
a cloud account.

It is **not** a secure store or an access-control system. What a pack enforces is the pack's own business
(see its SECURITY.md); by default treat every emulated service as accepting any credentials and holding data
unencrypted in memory. Run it in local and CI environments only, on networks you control; never expose it to
the internet, and never put real credentials or real data in it.

Packs are downloaded plugins. localcloud runs only a pack whose signature names a `localcloud-io` repository's
release workflow, and pins its digest in `localcloud.lock`.

## Reporting a vulnerability

Report privately through **Security → Report a vulnerability** on this repository, not in a public issue. A
report that localcloud can be made to run an unsigned or unpinned pack, reach a real cloud endpoint, change
the current kube or docker context, or read or write files outside its own state is the kind this is for.

## Supported versions

Only the latest release receives fixes.

## Verifying a release

Releases are signed with [cosign](https://github.com/sigstore/cosign) keyless signing: the signature is tied
to the GitHub Actions workflow that built the release, not to a key someone could leak.

Each tag's release is built by `.github/workflows/release.yml`, which runs the shared release workflow in
[blairham/.github](https://github.com/blairham/.github) (`.github/workflows/go-release.yml`). The signing
identity is that shared workflow; the certificate also names this repository and the commit the tag points
at, and the commands below check all three.

**Downloads.** `checksums.txt` is signed; it lists the digest of every archive. Verify the signature, then
the archives against it:

```sh
VERSION=v0.0.0
cosign verify-blob \
  --certificate-identity-regexp '^https://github\.com/blairham/\.github/\.github/workflows/go-release\.yml@' \
  --certificate-github-workflow-repository localcloud-io/localcloud \
  --certificate-github-workflow-sha "$(gh api "repos/localcloud-io/localcloud/commits/$VERSION" --jq .sha)" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --bundle checksums.txt.sigstore.json checksums.txt
sha256sum --check --ignore-missing checksums.txt
```

**Build provenance.** Every archive carries SLSA build provenance: which workflow run, commit and tag
produced it. It is in GitHub's attestation store and attached to the release as
`localcloud-$VERSION.intoto.jsonl`:

```sh
gh attestation verify localcloud_Linux_x86_64.tar.gz --repo localcloud-io/localcloud \
  --signer-workflow blairham/.github/.github/workflows/go-release.yml
```
