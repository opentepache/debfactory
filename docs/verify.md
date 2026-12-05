# Verify a package

*[Español](verificar.md) · English*

How to check on your own, without credentials, that a package from `https://apt.opentepache.org`
is the one its provenance page says and that it comes from the declared source code or binary.

## What can be proven

Each published version has a provenance page,
`https://apt.opentepache.org/packages/<package>/<version>/`, and its `provenance.json`. It lists
the commit of the [`opentepache/packages`](https://github.com/opentepache/packages) repository
with the manifest and lockfile that produced it (`manifest_commit`), the GitHub Actions run that
built it, the attestations of each `.deb` and the installation tests.

The chain you can check is:

1. **Signed index.** `InRelease` is signed with the repository key, whose master key has the
   fingerprint published on the home page.
2. **The `.deb` is the recorded one.** Its sha256 matches in `Packages` (covered by the
   signature) and in `provenance.json`.
3. **It was built on GitHub Actions.** If the `.deb` was built there, it has a Sigstore
   attestation that ties it to the `opentepache/packages` run.
4. **It rebuilds identically.** From `manifest_commit`, with the same tool, in containers, the
   package gives the same sha256 again.

What step 4 proves depends on the package's level (`level` in `provenance.json`):

- **Level 1** (almost all): the `.deb` repackages the official upstream binary. The rebuild
  proves it comes exactly from that binary and that manifest. The binary was verified when the
  lockfile was pinned, against whatever upstream publishes: its checksums, its signature with a
  key pinned in the manifest or its SLSA attestation. Whether the upstream binary matches its
  source code is upstream's responsibility, and can only be checked if it publishes attestations
  (see [below](#upstream-provenance)).
- **Level 2** (built from source, e.g. ghostty): before building, the source tarball is compared
  with upstream's git tag; each `.deb` is built twice in different environments and is only
  published if both are identical. The rebuild compiles it again from source and compares the
  sha256: it is the proof that it came from the declared code.

None of these checks says the upstream software is trustworthy: they ensure that what you
install is exactly what upstream published and that nobody altered it along the way.

## Requirements

Linux (Debian or Ubuntu) with:

- Go 1.26 or later and `git`, to build the tool.
- `gpg`, `gpgv` and `xz-utils` (`sudo apt-get install -y gnupg gpgv xz-utils`).
- Docker: the attestation is checked with cosign in a container, and the rebuild runs in
  containers.
- To rebuild an arm64 package on an amd64 machine, `qemu-user-binfmt`.

## Get the tool at the right version

The rebuild only gives the same sha256 with the debfactory version used when publishing. The
packages repository pins it in `debfactory.version`, so you only need to read it at
`manifest_commit`:

```sh
pkg=atuin ver=18.25.1-0~tepache1
commit=$(curl -fsS "https://apt.opentepache.org/packages/$pkg/$ver/provenance.json" |
  python3 -c 'import json,sys; print(json.load(sys.stdin)["manifest_commit"])')
tool=$(curl -fsS "https://raw.githubusercontent.com/opentepache/packages/$commit/debfactory.version")

git clone https://github.com/opentepache/debfactory.git
cd debfactory && git checkout "$tool"
go build -o debfactory ./cmd/debfactory
```

The Debian version (`18.25.1-0~tepache1`) appears on the package page and in
`apt-cache policy <package>`.

Instead of building it, you can download the binary GitHub published for that commit (since the
`tool.yml` workflow exists; earlier versions can only be built) and verify its attestation:

```sh
gh release download "tool-$tool" --repo opentepache/debfactory --pattern debfactory-linux-amd64
gh attestation verify debfactory-linux-amd64 --repo opentepache/debfactory \
  --signer-workflow opentepache/debfactory/.github/workflows/tool.yml \
  --source-digest "$tool" --source-ref refs/heads/main --deny-self-hosted-runners
install -m 755 debfactory-linux-amd64 debfactory
```

To avoid depending on GitHub, build it yourself with the same recipe and compare: the result is
identical byte for byte.

```sh
GOTOOLCHAIN=go$(sed -n 's/^go //p' go.mod) CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags "-X debfactory/internal/version.Commit=$tool" -o repro ./cmd/debfactory
cmp repro debfactory-linux-amd64 && echo identical
```

## Run the verification

```sh
./debfactory verify atuin 18.25.1-0~tepache1 --suite trixie --arch amd64
```

It goes through the four steps and ends with `verificado` (verified) or with `no verificado`
(not verified) and the reason; an environment error (network, Docker) is not a result. Options:

| Option | Use |
|---|---|
| `--suite S` | Suite of the index being checked (default: the first one tested). |
| `--arch A` | `amd64` (default) or `arm64`. |
| `--no-rebuild` | Skips the rebuild (step 4): only signature, sha256 and attestation. |
| `--keyring F` | Uses your keyring instead of the published one. Without it, the published one is checked against the fingerprints on the site. |
| `--site URL` | Another mirror of the repository. |

## Manual checks

Almost everything can also be checked without the tool:

- **The key.** `gpg --show-keys --with-fingerprint /etc/apt/keyrings/debfactory.gpg`: the master
  key (`pub`) fingerprint must match the one on the home page. With the right key, apt already
  rejects any altered index or `.deb`.
- **The `.deb`.** `apt-get download <package>` and `sha256sum` of the file: it must match the
  sha256 on the provenance page.
- **The attestation.** With a `gh` that has `gh attestation` (2.49 or later):
  `gh attestation verify <file>.deb --repo opentepache/packages`. The Sigstore link on the
  provenance page leads to the same entry in the transparency log.
- **The manifest and the lockfile.** In `opentepache/packages`, at `manifest_commit`,
  `packages/<package>/` has where the binary or source code is downloaded from, its pinned sha256
  and the upstream signature or key that was required.

## Upstream provenance

For level 1, the last link of the chain is the upstream binary. If upstream publishes GitHub
attestations, you can check them on the file whose sha256 the lockfile pins, for example:

```sh
gh attestation verify atuin-x86_64-unknown-linux-musl.tar.gz --repo atuinsh/atuin
```

If the upstream release is immutable, GitHub also signs a release attestation that ties each file
to the repository and the tag. The tool verifies it like the SLSA one (with GitHub's trust root),
and the provenance page says which kinds were verified. To check it yourself:

```sh
gh release verify-asset v3.15.0 shfmt_v3.15.0_linux_amd64 --repo mvdan/sh
```

If upstream only publishes checksums or signs its releases, that is what the lockfile verified;
there is no way to tie its binary to its source code without building it, which is what level 2
does.
