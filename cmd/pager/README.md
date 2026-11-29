# GOpsKit pager

Build, validate and preview portable static websites with optional compiled-in
Helm repository and Artifact Hub plugins.

```sh
pager validate --config pager.yaml
pager build --config pager.yaml --dry-run
pager build --config pager.yaml
pager serve --config pager.yaml
```

See the [complete guide and configuration examples](../../docs/pager.md).
Use `pager --version` to distinguish GOpsKit pager from a system text viewer: its
output starts with `GOpsKit pager`, followed by a space and the version.
