<p align="center">
    <!-- Go Operations Toolkit -->
    <img src="https://github.com/adnoctem/artwork/blob/8a9d84ca8d91a61bd1f69fdc1ba6362ccbcb5060/projects/gopskit/icon/gopskit.svg?raw=true" alt="GOpsKit Logo" width="256">
    <h1 align="center">Go Operations Toolkit</h1>
</p>

[![License](https://img.shields.io/github/license/adnoctem/gopskit?label=License)][license]
[![go.mod version](https://img.shields.io/github/go-mod/go-version/adnoctem/gopskit?logo=go)][go]
[![Language](https://img.shields.io/github/languages/top/adnoctem/gopskit?label=Go&logo=go)][go]
[![Testing](https://github.com/adnoctem/gopskit/actions/workflows/testing.yaml/badge.svg)][ci_testing_workflow]
[![GitHub Release](https://img.shields.io/github/v/release/adnoctem/gopskit?label=Release)][github_releases]
[![GitHub Activity](https://img.shields.io/github/commit-activity/m/adnoctem/gopskit?label=Commits)][github_commits]
[![Bazel](https://img.shields.io/badge/Bazel-built-brightgreen?logo=bazel&logoColor=43A047)][bazel]
[![Renovate](https://img.shields.io/badge/Renovate-enabled-brightgreen?logo=renovate&logoColor=1A1F6C)][renovate]
[![PreCommit](https://img.shields.io/badge/PreCommit-enabled-brightgreen?logo=precommit&logoColor=FAB040)][precommit]

`GOpsKit` (**Go** **Op**erations Tool**kit**) is an open-source [MIT][license]-licensed [Go][go]-based toolkit for
working with [Kubernetes] [kubernetes] Clusters `v1.26` and above. The project is built using Google's [Bazel][bazel]
build system in combination with their first-party [Gazelle][gazelle] `BUILD` file generator.

## 📖 Overview

Managing high-stakes backbone components like Vault or Keycloak themselves with Helm? [`carto`][carto] renders,
diffs, applies and rolls back charts using a deterministic base+overlay values-merge strategy - it's the intended
replacement for our [Helmfile][helmfile] workflows. The toolkit also offers a plethora of
other functionalities like setting up HashiCorp's [Vault][vault] with [`waltr`][waltr], registering various
applications for SSO authentication with [Keycloak][keycloak] using [`ssolo`][ssolo]. Are you running your own custom
private Certificate Authority using [Smallstep's CA][smallstep_certificates]? Then you'd likely want to generate and
manage PKI values using [`steppa`][steppa].

## ✨ TL;DR

```shell
# build all projects at once - requires Bazel at .bazelversion
bazel build //...
```

## 🔏 Verifying a Release

Releases after v1.5.0 are signed keylessly with [Sigstore][sigstore], by the release workflow itself; there is no
signing key. Each release publishes `CHECKSUMS_SHA256.txt`, covering every tarball, and
`CHECKSUMS_SHA256.txt.sigstore.json`, the [cosign][cosign] bundle that signs it. Verify the checksum file's
signature, then the tarball against it:

```shell
base=https://github.com/adnoctem/gopskit/releases/latest/download
curl -fsSLO "$base/carto_linux_amd64.tar.gz"
curl -fsSLO "$base/CHECKSUMS_SHA256.txt"
curl -fsSLO "$base/CHECKSUMS_SHA256.txt.sigstore.json"

cosign verify-blob \
  --bundle CHECKSUMS_SHA256.txt.sigstore.json \
  --certificate-identity 'https://github.com/adnoctem/gopskit/.github/workflows/release.yaml@refs/heads/main' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  CHECKSUMS_SHA256.txt
sha256sum -c --ignore-missing CHECKSUMS_SHA256.txt
tar -xzf carto_linux_amd64.tar.gz
```

Each tarball also has a SLSA build provenance attestation, stored with GitHub, which names the commit and the
workflow run that built it:

```shell
gh attestation verify carto_linux_amd64.tar.gz \
  --repo adnoctem/gopskit \
  --cert-identity 'https://github.com/adnoctem/gopskit/.github/workflows/release.yaml@refs/heads/main'
```

The [gopskit bridge][bridge] image is signed by digest, the multi-architecture index and each architecture's
image alike:

```shell
cosign verify ghcr.io/adnoctem/gopskit-bridge@sha256:<digest> \
  --certificate-identity 'https://github.com/adnoctem/gopskit/.github/workflows/release.yaml@refs/heads/main' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

The identity is the release workflow at the branch it ran on. Releases are cut from `main`; one made from `next`
is signed as `https://github.com/adnoctem/gopskit/.github/workflows/release.yaml@refs/heads/next`, and verifies
only with that identity. The [Security Policy][security_verifying] explains what each check proves.

## 🛠️ Tools

Like most modern [Go][go] projects the various executables are located within the [cmd][cmd] directory, each with
its own README documenting how to use it. Here's a quick-reference list as an overview:

- [`carto`][carto]: manage Kubernetes backbone components (Helm charts) with the Helm SDK
- [`pager`][pager]: build and preview portable static websites with optional Helm and Artifact Hub plugins
- [`plattr`][plattr]: create a platform cluster's provider credentials, volume encryption and DH parameter Secrets
- [`ssolo`][ssolo]: set up Keycloak realms and the OIDC clients applications sign their users in with
- [`steppa`][steppa]: create a private certificate authority for [Smallstep's step-ca][smallstep_certificates]
- [`waltr`][waltr]: initialize, unseal and configure [HashiCorp's Vault][vault]

Every flag can also be set in a configuration file or, for secrets, the environment - see
[configuring the CLIs][configuration]. Services inside a cluster are reached through the [gopskit
bridge][bridge], which the CLIs set up with `<cli> proxy setup`.

### 🔃 Contributing

Refer to our [documentation for contributors][contributing] for contributing guidelines, commit message
formats and versioning tips.

### 📥 Maintainers

This project is owned and maintained by [Ad Noctem Collective][org] refer to the [`AUTHORS`][authors] or [`CODEOWNERS`][owners]
for more information. You may also use the linked contact details to reach out directly.

### ©️ Copyright

- _Assets provided by:_ **[IconScout](https://iconscout.com)**
- _Sources provided by:_ **[Ad Noctem Collective][org]** under the **[MIT License][license]**

<!-- INTERNAL REFERENCES -->

<!-- Project references -->

[cmd]: cmd
[ssolo]: cmd/ssolo
[waltr]: cmd/waltr
[steppa]: cmd/steppa
[plattr]: cmd/plattr
[carto]: cmd/carto
[pager]: docs/pager.md

<!-- File references -->

[license]: LICENSE
[contributing]: docs/CONTRIBUTING.md
[security_verifying]: docs/SECURITY.md#verifying-releases
[configuration]: docs/configuration.md
[bridge]: cmd/gopskit-bridge
[authors]: .github/AUTHORS
[owners]: .github/CODEOWNERS
[ci_testing_workflow]: https://github.com/adnoctem/gopskit/actions/workflows/testing.yaml

<!-- General links -->

[org]: https://github.com/adnoctem
[kubernetes]: https://kubernetes.io
[vault]: https://vaultproject.io
[keycloak]: https://www.keycloak.org/
[go]: https://go.dev
[bazel]: https://bazel.build
[gazelle]: https://github.com/bazelbuild/bazel-gazelle
[helmfile]: https://github.com/helmfile/helmfile
[smallstep_certificates]: https://github.com/smallstep/certificates
[github_releases]: https://github.com/adnoctem/gopskit/releases
[github_commits]: https://github.com/adnoctem/gopskit/commits/main/

<!-- Third-party -->

[renovate]: https://renovatebot.com/
[sigstore]: https://www.sigstore.dev/
[cosign]: https://github.com/sigstore/cosign
[precommit]: https://pre-commit.com/
