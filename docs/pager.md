# Pager

`pager` builds portable static websites from local files. Markdown, templates,
opaque copies and optional compiled-in plugins share one validation and rendering
pipeline. There is no required Helm input, network fetching, external runtime,
shell hook, Git operation, Kubernetes client or proxy configuration.

Build with `bazel build //cmd/pager` or `go build -o /tmp/gopskit-pager ./cmd/pager`.
The Bazel executable is `bazel-bin/cmd/pager/pager_/pager`. Release discovery
automatically includes this binary: `pager_amd64` inside `pager_linux_amd64.tar.gz`
and `pager_arm64` inside `pager_linux_arm64.tar.gz`, covered by
`CHECKSUMS_SHA256.txt`. Semantic-release determines the release version.

Some systems already provide `/usr/bin/pager` as a terminal text viewer. Use an
explicit binary path or put GOpsKit's installation directory first in `PATH`.
`pager --version` always starts with `GOpsKit pager` followed by a space, allowing scripts to check
the binary's identity without opening a terminal viewer.

## Commands and paths

```sh
pager validate --config pager.yaml
pager build --config pager.yaml --dry-run
pager build --config pager.yaml
pager build --config pager.yaml --force
pager serve --config pager.yaml --host 127.0.0.1 --port 8080
```

All three commands accept `--source-dir`, `--published-dir` and `--output-dir`.
Defaults are `.`, no published root, and `../pager-output`. Explicit CLI paths
are relative to the current working directory. Paths supplied by configuration
are relative to the selected configuration file, including command-scoped roots.
Paths in `site` are relative to their input root; layouts and plugin templates are
relative to the source root. Use slash-separated relative paths inside `site`.

The shared configuration search is `./pager.yaml`, the user's configuration
directory (`pager/pager.yaml`), then `/etc/pager/pager.yaml`. `--config` selects a
specific file. Explicit flags override settings. Unknown settings, plugin names
and plugin fields are errors, including fields of disabled plugins. No environment
bindings are defined for pager. See [shared configuration](configuration.md).

`validate` renders and checks the same complete snapshot as `build`, without
writing the output directory. It does not require `--force` for existing output.
`build --dry-run` prints sorted output paths, sizes and SHA256 hashes plus the
ownership marker, without destination writes; replacement still requires `--force`.
Errors and diagnostic messages go to stderr. Plans go to stdout. Output has no
timestamps and repeated builds from identical inputs produce identical bytes.

## A plain static website

The runnable [plain example](examples/pager/plain/pager.yaml) uses no plugins:

```yaml
source-dir: site
output-dir: dist/pages
site:
  title: Project notes
  description: A small portable website
  base-url: https://example.org/project/
  files:
    - { path: README.md, to: index.html, render: markdown }
    - { path: docs, to: docs, render: markdown }
    - { path: assets, to: assets }
    - { path: data.json, to: data.json, validate: json }
```

Each mapping has `from: source` (default) or `from: published`, an input `path`
and output-relative `to`. `render` is `copy` (default) or `markdown`. A directory
mapping recurses; Markdown mode renders `.md` files to `.html` and copies other
files unchanged. A single Markdown mapping uses its exact `to` filename.
`validate: yaml` or `validate: json` adds generic syntax validation without changing
bytes. YAML may contain multiple documents. No Helm-specific rule applies to core
mappings. Copy mode preserves every byte, including binary files and YAML comments.

Local links and images are parsed, including Markdown reference links, inline
HTML `href`/`src`, heading fragments and explicit anchors. Mapped source links are
rewritten to output URLs beneath `base-url`. Otherwise a relative link must resolve
to an output file or a source file covered by the optional repository mapping:

```yaml
site:
  repository:
    url: https://code.example/project/blob/main/
    path: .
```

This maps existing source-only files to that URL prefix, so nested pages can link
to source code or documentation that is not published. `path` is a local directory
inside the source root. External links are checked for safe URL syntax, never
fetched. Local output links and fragments must resolve. Absolute paths must include
the configured base path (for example `/project/assets/logo.svg`). Directory links
resolve `index.html`; extensionless links also resolve `.html`.

Blackfriday v2 provides tables, fenced code, strikethrough, reference links,
automatic heading IDs and explicit `{#anchor}` headings. Inline HTML (including
images, anchors and disclosure elements) is retained. This is not the complete
GitHub Markdown implementation: no GitHub task-list UI, emoji expansion, alerts,
Mermaid execution or exact GitHub heading-slug compatibility is promised. Use an
explicit heading ID or `<a id="anchor"></a>` for stable links. Authored Markdown
HTML, templates and opaque HTML copies are trusted website content, not sanitized
untrusted user submissions. Metadata and template values are HTML escaped;
`javascript:`, `data:` and other executable URL schemes in rendered links are
rejected. Opaque copies are never rewritten or sanitized.

The embedded layout is responsive, keyboard accessible and supports light/dark
colors. `site.layout` can name a Go `html/template` file. Its data is
`.Site` (Title, Description, BaseURL), `.Title`, `.Path`, `.BasePath`, `.Content`,
`.Data` and `.Navigation` (Title, URL). `.Content` is already rendered HTML. Use
`{{.Content}}`; do not re-escape it. Layouts replace the whole document. Links in
layouts also participate in validation. Templates have only Go's standard
functions; no filesystem, shell or network functions are exposed.

## Helm repository plugin

The [Helm example](examples/pager/helm.yaml) is intended for a repository's
`config/pages/pager.yaml`. It copies `dist/published/index.yaml` byte-for-byte while
the optional Helm plugin reads and validates that same input. Pager never writes
the historical index, edits charts or synthesizes package URLs.

```yaml
site:
  plugins:
    helm:
      enabled: true
      index: { from: published, path: index.yaml }
      repository-url: https://example.org/charts/
      charts-dir: charts
      readme: README.md
      browse:
        enabled: true
        path: .
        catalog: charts/index.html
        missing-readme: fallback
      downloads:
        enabled: true
        title: Published downloads
        versions: 0
        selection: all
```

`enabled` defaults to false, as do `browse.enabled` and `downloads.enabled`.
With browsing off the index is still validated, but no chart sources are required
and no pages or navigation are generated. Downloads independently control the
section appended to browsing pages; they do not create pages when browsing is off.

The index must have `apiVersion: v1` and an `entries` mapping (an empty mapping is
valid). Entries require consistent chart names, chart API `v1`/`v2`, semantic
versions, unique normalized versions, SHA256 digests and at least one HTTP(S) or
relative package URL. Relative URLs resolve against `repository-url`, which is
required when any package URL is relative. Absolute package hosts are unrestricted.
All URLs come from the index; the historical source bytes remain untouched.

Immediate directories under `charts-dir` are identified by their `Chart.yaml`
name and version, not their directory name. `readme` is a literal relative path
within each such directory (default `README.md`). Browser paths use the validated
chart name: `browse.path: .` gives `<name>/index.html`. Catalog defaults to
`charts/index.html`. Current source-only charts are included and labeled
unpublished. Source documentation is labeled with the current Chart.yaml version;
published packages may differ and are never presented as version-specific docs.

Historical index entries without a local README get a fallback page and diagnostic.
`missing-readme: omit` instead omits their pages/catalog entries and reports that
choice. Download entries sort by semantic version descending, including prereleases
in their semantic position. `selection: all` includes all releases, `stable`
excludes prereleases, and `latest` selects the highest stable release (or highest
prerelease when no stable release exists). `versions: 0` means unlimited; a positive
number limits the selected list. Version, appVersion, SHA256 and each package URL
are displayed. Cross-origin `download` attributes cannot guarantee a save dialog.

All layouts receive `.Data.helm.Charts`: Name, URL, SourceVersion, Published and
Releases (Version, AppVersion, Digest, URLs). The default layout links to the browse
catalog on every page, so the landing README needs no hardcoded chart list.
`browse.layout` overrides the page layout, `browse.catalog-template` the catalog
body (`.Charts`), and `downloads.template` the download section (`.Title`, `.Chart`,
`.Releases`). Template paths are source-relative. Generated/manual destination
collisions are rejected centrally, as are generated-page broken links.

## Artifact Hub plugin

```yaml
site:
  plugins:
    artifacthub:
      enabled: true
      metadata: { from: source, path: config/pages/artifacthub-repo.yml }
      to: artifacthub-repo.yml
      baseline: { from: published, path: artifacthub-repo.yml }
      bootstrap: false
```

The metadata needs a nonzero `repositoryID` UUID. Owners, when supplied, require
name and email. Other upstream metadata fields are preserved. Output is the exact
original file; pager never generates an identity. `to` defaults to
`artifacthub-repo.yml`. If configured, the baseline must have the same UUID.
`bootstrap: true` permits an absent baseline for an intentional first publication,
with a diagnostic; it never permits a malformed baseline or identity mismatch.
Without a configured baseline only the supplied metadata is validated.

## Output safety and preview

Plain directories and Git worktrees are valid inputs; a `.git` file needs no
special handling. Output may be beneath the source root, such as `dist/pages`,
but must be disjoint from the published root. It cannot equal or contain an input
root or the configuration file. Actual inputs cannot be inside output; directory
mappings cannot include output, even before it exists. Symlinks, path traversal,
nonregular input files, nonportable destination names, reserved `.git` paths and
case-insensitive file/directory collisions are rejected. The `__pager/` output
namespace is reserved for preview endpoints. These checks apply under
`--force` too. Choose explicit content directories rather than mapping the whole
checkout into a nested output directory.

A new or empty destination is accepted. Existing nonempty output requires
`--force` (or `-f`) and pager's `.pager-output` ownership marker. Force never
permits arbitrary directory cleanup or a destination containing a Git checkout.
The complete snapshot is validated before any destination write, then written to
a sibling staging directory. Replacing output renames the prior directory to a
backup and the stage into place; if installation fails, pager attempts rollback
and reports the backup path if rollback fails. There is a brief missing-path window
between renames: this is not a universal atomic directory exchange. Filesystem
errors, process termination and power loss can leave a stage or backup. Use one
writer and do not concurrently mutate inputs or output directories; these checks
are not a defense against a hostile process racing filesystem changes. Each input
file is read once per build and reused, but a whole source checkout is not an
atomic filesystem snapshot.

`serve` keeps private immutable snapshots in memory and never writes production
output. It accepts only `localhost` or loopback IPs. The default URL is
`http://127.0.0.1:8080/` plus the configured base path; `/charts/` works without
changing configuration. Directory routes redirect to trailing slashes, including
`/charts/name` to `/charts/name/`. The logged URL includes the actual selected port
(`--port 0` chooses a free port).

Portable content polling watches source, published inputs, layouts and configuration
including additions, removals and renames. It skips output, `.git`, `.cache`, `cache`
and pager's staging/backup directories. Defaults are `--poll-interval 500ms` and
`--debounce 200ms`. A successful rebuild swaps the whole snapshot and sends an SSE
reload event. Failed rebuilds log the error and retain the previous snapshot until
inputs are fixed. Configuration reload preserves explicit CLI overrides; bind host,
port and polling timing are startup settings and require restarting to change.
The browser reload script is served only in preview, never in production artifacts.
SIGINT/SIGTERM stop the HTTP server and watchers cleanly.

## Internal extension boundary

The internal registry strictly decodes plugin-owned settings. Each plugin receives
a context with checked local input access and returns generic documents, assets,
data, navigation and diagnostics after reading and validating its inputs. Core
then checks all paths/collisions, renders shared templates, validates links and
produces the snapshot. Plugins have no destination writer. This is an internal
compiled-in interface, not an exported compatibility promise or dynamic plugin
ecosystem. Disabled plugins read no inputs.
