# `gopskit` Security Policy

## Reporting a Vulnerability

Report suspected vulnerabilities privately to [info+gopskit@adnoctem.co][report_contact]. Do not open a public
issue with exploit details, credentials or private system information before maintainers have had an opportunity
to assess the report.

Useful reports include the affected CLI and its version (`<cli> version`), or the gopskit-bridge image tag or
digest, a minimal reproduction using synthetic data, the expected and the observed behavior, the likely impact and
the access it requires, and a contact address for follow-up.

Remove secrets, tokens and unrelated personal information from examples and logs. If a credential has already been
exposed, revoke or rotate it at the service that issued it; deleting a file or log does not invalidate it.

Maintainers will assess the report, discuss reproduction or mitigation as needed, and coordinate a fix and public
disclosure when appropriate. This project is maintained on a best-effort basis and does not promise a fixed response
or remediation deadline.

## Versions and Fixes

Fixes target the current release line and are published in a new release; earlier releases do not receive
backports. gopskit follows semantic versioning, so a breaking change takes a new major version - read the release
notes before upgrading, and pin a version or an image digest for reproducible deployments. `latest` tags and
`releases/latest` download URLs always move to the newest release.

## Verifying Releases

Releases after v1.5.0 are signed keylessly through [Sigstore][sigstore]; v1.5.0 and earlier carry only the
checksum file. No long-lived signing key exists. The release workflow asks GitHub for an OpenID Connect token,
which names the repository, the workflow file and the branch the run was on, and exchanges it for a short-lived
certificate from Sigstore's certificate authority. The signature and the certificate are recorded in Sigstore's
public transparency log, Rekor. A verifier therefore trusts a workflow identity rather than a key, and should pin
the exact identity and issuer rather than a pattern:

| Release made from | Certificate identity                                                                 |
| ----------------- | ------------------------------------------------------------------------------------ |
| `main`            | `https://github.com/adnoctem/gopskit/.github/workflows/release.yaml@refs/heads/main` |
| `next`            | `https://github.com/adnoctem/gopskit/.github/workflows/release.yaml@refs/heads/next` |

The issuer is always `https://token.actions.githubusercontent.com`. Releases are cut from `main`: the Testing
workflow dispatches the release workflow after every successful push there, and that dispatch always runs on the
default branch. A release from `next` happens only when the workflow is run by hand on that branch, so check which
branch a release came from before deciding which identity to accept.

What a release signs, and how to check it:

- **`CHECKSUMS_SHA256.txt`** covers every tarball and is signed with `cosign sign-blob`. The signature,
  certificate and log entry are published beside it as `CHECKSUMS_SHA256.txt.sigstore.json`. Verify the file with
  `cosign verify-blob`, giving it the bundle, the identity and the issuer, then each tarball against the file with
  `sha256sum -c`. The file is signed before the release is published, so a release without its bundle is a partial
  one.
- **Each tarball** has a SLSA build provenance attestation from `actions/attest-build-provenance`, stored with
  GitHub. `gh attestation verify` with `--repo adnoctem/gopskit` and `--cert-identity` checks it and shows the
  commit and the workflow run that built the tarball.
- **The `ghcr.io/adnoctem/gopskit-bridge` image** is signed by digest with `cosign sign --recursive`, which covers
  the multi-architecture index and each architecture's image. Verify it by digest with `cosign verify`, giving it
  the identity and the issuer.

The root [README][readme_verifying] shows the complete commands. A valid signature proves that the release workflow
on that branch produced the artifact, and that nobody changed it afterwards - on GitHub, in GHCR or in transit. It
does not prove that the commit it was built from is free of defects, and anyone able to push to `main` or `next` and
run the workflow can produce a validly signed release.

The gopskit-bridge image is built from the release tag in CI without a shared build cache and contains the static
binary and nothing else. `proxy setup` deploys it by tag, the release matching the CLI's own version; pass
`--image ghcr.io/adnoctem/gopskit-bridge@sha256:<digest>` to deploy a digest you have verified.

## Trust and Privilege Boundaries

- **The CLIs act with the credentials you give them.** `carto`, `plattr`, `ssolo`, `steppa` and `waltr` change
  Kubernetes, Vault and Keycloak with your kubeconfig and the tokens and passwords passed to them; they hold no
  privilege of their own. Run them from a trusted machine, with credentials scoped to what the command needs.
- **The gopskit bridge** listens only on loopback inside its Pod, so the only way in is a port-forward, and
  Kubernetes RBAC - permission to port-forward to Pods in the bridge's namespace - is its access control. Anyone
  with that permission can reach every service the bridge can. Its optional NetworkPolicy limits that to DNS and the
  namespaces given with `--allow-namespace`. The [bridge README][bridge_security] describes its security model.
- **Configuration files and charts** are trusted input. A `carto` backbone or chart and a `waltr` or `ssolo`
  configuration decide what is installed and granted in the cluster; review them before applying them.

## Secrets and Diagnostics

Every secret a CLI takes can be passed through an environment variable, which the [configuration
guide][configuration] lists, or a file readable only by you. Several also have command-line flags, such as
`--token` and `--password`; prefer the environment or a file, since command-line arguments end up in shell history
and the process list. `waltr init` stores Vault's root token and keys in a file, per `--environment` in the cache directory or at
`--credential-file`, for later commands to read; protect that file like the root token itself. Secret scanning runs
in CI on every push and pull request but does not guarantee that every sensitive value is detected.

<!-- File references -->

[readme_verifying]: ../README.md#-verifying-a-release
[bridge_security]: ../cmd/gopskit-bridge/README.md#security-model
[configuration]: configuration.md

<!-- General links -->

[sigstore]: https://www.sigstore.dev/

<!-- Contact links -->

[report_contact]: mailto:info+gopskit@adnoctem.co
