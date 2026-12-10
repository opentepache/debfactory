# debfactory

*[Español](README.md) · English*

debfactory is the tool that builds, tests, signs and publishes **OpenTepache**
(<https://apt.opentepache.org/>), an APT repository with recent versions of free software that
Debian and Ubuntu don't offer up to date: command-line and development tools, editors, terminals
and other applications, for amd64 and arm64. Each package is a data file (a manifest), with no
per-package code, and comes from its project's official stable release.

## Using the repository

The home page, in English and Spanish, has the command to add it (it detects your release), the
key fingerprint and a page per package. The
[user guide](https://github.com/opentepache/packages/blob/main/docs/user.md) documents the same
steps, how to go back to an earlier version and how to remove it.

Like backports, the repository has low priority (`NotAutomatic` and `ButAutomaticUpgrades`): if
your distribution also has a package, `apt` installs its own. You ask for the OpenTepache one
with its own suite, `<suite>-opentepache` (`Codename` is the usual one, so the `sources.list`
line doesn't change), and whatever you install from here keeps being upgraded from here:

```sh
sudo apt install -t trixie-opentepache neovim
```

## Verifying a package

Anyone can check, without credentials, that a published package is the one recorded on its
provenance page, that it was built on GitHub Actions and that it rebuilds identically from its
manifest:

```sh
debfactory verify atuin 18.25.1-0~tepache1 --suite trixie --arch amd64
```

The [Verify a package](docs/verify.md) guide explains what each step proves for packages that
repackage the official binary (level 1) and for those built from source (level 2), how to get
the tool at the version a package was published with, and how to check it by hand.

## Requesting a package

Open an issue with the
[Request a package](https://github.com/opentepache/packages/issues/new?template=solicitar-paquete.yml)
template in `opentepache/packages`. Any free software with stable releases that Debian and
Ubuntu don't have up to date, and whose author doesn't maintain an APT repository, is accepted;
the full criteria are in the [constitution](.specify/memory/constitution.md) (principles IV, V
and VII, in Spanish). If the project is useful to you, give it a star on GitHub.

## Development

The project's rules are in the [constitution](.specify/memory/constitution.md) and the design of
each phase is in [specs/](specs/) (both in Spanish).

**Two repositories** ([specs/004-split-repos](specs/004-split-repos/spec.md)). This one,
`opentepache/debfactory`, has the tool. The manifests, configuration, published state and
workflows live in [`opentepache/packages`](https://github.com/opentepache/packages), cloned next
to it as `../packages`: the `just` recipes work on it (`DEBFACTORY_ROOT` changes that). The
tests use the frozen copy in `testdata/project/`.

### Requirements

Debian trixie with `trixie-backports`, `golang-1.26`, `just`, `qemu-user-binfmt` and Docker; to
publish, also `aptly` and `rclone` (`sudo apt install aptly rclone`). The step-by-step guide is
in the [quickstart](specs/001-manifest-deb-builder/quickstart.md). `debfactory` checks Docker
and binfmt at startup and exits with code 3 if something is missing.

### Components

**Manifest** (`packages/<name>/<name>.yaml`). Describes a tool: which official release each
architecture is downloaded from, which files it installs and where, its expected license,
completions, man pages, relationships and excluded suites. It is validated by a JSON Schema
([manifest.v1.schema.json](specs/001-manifest-deb-builder/contracts/manifest.v1.schema.json))
plus semantic rules; errors name the file, field and rule. Examples in
[contracts/examples/](specs/001-manifest-deb-builder/contracts/examples/).
Command: `debfactory validate [pkg…]`.

**Lockfile** (`packages/<name>/<name>.lock.yaml`). Stores, per version, the sha256 of each
artifact, of the license text and of the upstream checksums file, and the release date. Only
`lock` writes it, after checking against the upstream checksums and passing the license gate;
the build never touches it. Its diff is reviewed in git.
Command: `debfactory lock <pkg> [--force]` (and `--prune` to delete old versions).

**Configuration** (`config/`). What all packages share: maintainer, suites and their images,
architectures, lintian tags that can never be silenced, the ELF library to dependency map and
the license allowlist ([config.md](specs/001-manifest-deb-builder/contracts/config.md)).

**Cache** (`~/.cache/debfactory/sha256/`). Content-addressed downloads: a file only enters the
cache after its hash is verified, so whatever is in it is valid by definition. It can be deleted
at any time.

**Build**. Downloads and verifies, passes the license gate, assembles the tree with fixed
permissions and dates, computes `Depends` from the ELF files, generates copyright, changelog and
overrides, and packages with nfpm. Two builds of the same version give the same `.deb` byte for
byte. The result goes to `dist/` next to a `build.json`.
Command: `debfactory build <pkg> [--arch A] [--check-reproducible]` or `debfactory build --all`.

**lintian**. Runs in a `debian:trixie` container without network; an error not covered by an
override declared in the manifest fails the build. Security, license or copyright overrides are
forbidden by the configuration; the only way out for a security tag is to declare a verified
false positive (`lintian_false_positives`, only for the tags in `lintian.false_positive_tags`,
with path, reason and evidence; constitution 1.13.0). At level 1, a package MAY declare a real
embedded copy of a library listed in `lintian.embedded_libraries` (`embedded_libraries`, with
version, path and reason; constitution 1.16.0): the build checks the version in the binary and
the site shows it.
Command: `debfactory lint <deb…>` (the build already runs it).

**Installation tests**. For each non-excluded suite and the `.deb`'s architecture (arm64 through
qemu): installs with apt, cuts the network, runs the check command without a shell, checks the
version, purges and checks that no files are left. Writes `dist/<…>.test.json`.
Command: `debfactory test <pkg> [--arch A] [--suite S]` or `debfactory test --all`.

**APT repository**. Publishes the already built and tested `.deb` files in a signed repository
(configurable suites, today bookworm, trixie, forky, sid, noble, resolute and stonking; component
`main`; amd64 and arm64). The source of truth is `repo/state.yaml` in the `packages` repository,
in git: each publication or retirement generates a complete, signed tree with aptly, verifies it
and exposes it at once, so it is never left half done. It keeps the last 3 versions of each
package so apt can go back. `repo sync` uploads it with rclone to a local directory, to R2 or to
any S3 or VPS, in an order that never leaves indexes pointing at missing files. The master key
lives offline; the PC only has a signing subkey
([key operations](docs/operacion-llave.md), in Spanish). For end users: the
[user guide](https://github.com/opentepache/packages/blob/main/docs/user.md).
Commands: `debfactory publish <pkg> [version]`, `debfactory retire <pkg> <version> --reason …`,
`debfactory repo sync <destination>`, `debfactory repo verify [--dest D]`,
`debfactory repo rebuild`, `debfactory repo status`
([cli.md](specs/002-signed-apt-repo/contracts/cli.md)).

**Pipeline**. GitHub Actions in two tiers (phase 009). GitHub's free standard runners
(`ubuntu-24.04` and `ubuntu-24.04-arm`, without secrets) build the packages of both levels, the
two level 2 variants in separate jobs, and test each suite and architecture; each artifact
carries an attestation. Pull requests run entirely there. The PC, with the only self-hosted
runner (`debfactory-main`, user `dfpub`), independently verifies what reaches `main`
(attestations, double build, lintian, level 1 rebuild and an amd64 smoke test) and only then
signs, publishes, syncs, adds the entry to `repo/audit.jsonl` and opens a state PR that the
maintainer merges. Failures open issues that close themselves once things pass; every week the
indexes are signed again (30-day `Valid-Until`). The tool version is pinned by
`debfactory.version` in `packages` and the maintainer installs it with `just tool-install`
(green tests, embedded commit). If GitHub is unavailable, `ci main --local` does everything on
the PC.
Commands: `debfactory ci main|pr|rebuild|retire|refresh|site|restore-state-pr|doctor` and
`debfactory version`
([cli.md](specs/003-ci-pipeline/contracts/cli.md); [operations](docs/operacion-ci.md), in
Spanish).

The **release watcher** (`debfactory ci watch`, phase 005) checks each package's releases every
day and proposes new stable versions (48 h after they are published) as PRs, with its own GitHub
App; auto-merge is optional per package and never covers major version jumps or license changes
([specs/005](specs/005-upstream-release-watch/spec.md)).

The **website** (phases 006 and 011) is the repository's home page at
`https://apt.opentepache.org/`: commands to add it, fingerprint and a page per package, in
English and Spanish (`/es/`), without JavaScript. It is generated and uploaded by
[opentepache-site](https://github.com/opentepache/site), a separate application, from the
`site.json` that debfactory exports at the end of each `ci main`, `retire`, `refresh` and `site`
([specs/011](specs/011-site-app/spec.md)).

The **incremental pipeline** (phase 010) extends a published version to a new suite or
architecture on GitHub, only with its new combinations, and the PC verifies only that and
restores what was already published from its store. A PR only builds and tests the packages it
changes: a change of `debfactory.version` or of the shared configuration rebuilds nothing and
says so in warnings; the full check of what is published only runs with the `rebuild-all` label
([specs/012](specs/012-rebuild-on-demand/spec.md)). Level 2 also passes lintian on GitHub's `.deb` files and on the PC's
`.dsc`. Failure issues aren't duplicated and close themselves. `just tool-install` goes from
~38 to 15 minutes or less ([specs/010](specs/010-incremental-fast-pipeline/spec.md)).

### Shortcuts

```bash
just lock fnm                    # generates the lockfile
just build fnm                   # builds amd64 and arm64
just test fnm                    # tests on every suite × 2 architectures
just build-all                   # all packages
just check                       # gofmt, vet, unit and integration tests, ci-lint and validate (<= 4 min)
just e2e                         # E2E: builds the bob canary and the synthetic tepache-tiny and tests repo, site and level 2
just tool-install                # installs this version for the runners (clean tree and all tests)
just tool-install skip-tests     # the same without just check or just e2e
just publish fnm                 # publishes to the local APT repository
just sync r2                     # uploads the repository to the hosting and verifies it
```

The commands and their exit codes are in
[cli.md](specs/001-manifest-deb-builder/contracts/cli.md).

### Adding or updating a tool

1. Copy [example.yaml](specs/001-manifest-deb-builder/contracts/examples/example.yaml) to
   `packages/<name>/<name>.yaml` and adjust it. First, check that the tool isn't up to date in
   Debian stable, that its author has no APT repository and that no free community APT
   repository with reliable terms offers the current version (constitution V).
2. `just lock <name> && just build <name> && just test <name>`.

For a new version: change `version`, set `revision` back to `1` and repeat step 2.

## License

[MIT](LICENSE), the same as [`opentepache/packages`](https://github.com/opentepache/packages).
Packaged software keeps its project's license.
