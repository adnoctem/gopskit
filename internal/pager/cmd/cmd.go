package cmd

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"time"

	"github.com/adnoctem/gopskit/internal/pager/app"
	"github.com/adnoctem/gopskit/internal/pager/engine"
	"github.com/adnoctem/gopskit/internal/pager/plugins"
	"github.com/adnoctem/gopskit/internal/pager/preview"
	"github.com/adnoctem/gopskit/pkg/config"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

func NewRootCommand(a *app.State) *cobra.Command {
	root := &cobra.Command{Use: app.Name, Short: "Build and preview portable static websites", Long: "GOpsKit pager builds portable static websites with optional compiled-in plugins. It never fetches, commits or publishes content.", Version: a.Stamp.Version, SilenceErrors: true, SilenceUsage: true, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() }}
	root.SetVersionTemplate("GOpsKit pager {{.Version}}\n")
	root.CompletionOptions.HiddenDefaultCmd = true
	f := root.PersistentFlags()
	f.String("source-dir", ".", "Source root (CLI paths are relative to cwd; configured paths to the config file)")
	f.String("published-dir", "", "Optional published input root")
	f.String("output-dir", "../pager-output", "Generated output directory")
	config.AddFlag(root, app.Name)
	config.AddDocument(root, "site")
	for _, name := range []string{"build", "validate", "serve"} {
		command := &cobra.Command{Use: name, Args: cobra.NoArgs}
		switch name {
		case "build":
			command.Short = "Validate, render and stage a static website"
			command.Flags().BoolP("force", "f", false, "Replace existing pager-generated output")
			command.Flags().Bool("dry-run", false, "Print deterministic file plan without destination writes")
		case "validate":
			command.Short = "Run the complete build pipeline without destination writes"
		case "serve":
			command.Short = "Watch inputs and preview the last successful build on localhost"
			command.Flags().String("host", "127.0.0.1", "Loopback address for preview")
			command.Flags().Int("port", 8080, "Preview port (0 selects a free port)")
			command.Flags().Duration("poll-interval", 500*time.Millisecond, "Content polling interval")
			command.Flags().Duration("debounce", 200*time.Millisecond, "Quiet interval before rebuilding")
		}
		command.RunE = func(cmd *cobra.Command, _ []string) error {
			// Capture provenance before config.Load marks file-provided flags Changed.
			explicit := map[string]string{}
			cmd.Flags().Visit(func(f *pflag.Flag) { explicit[f.Name] = f.Value.String() })
			load := func() (engine.Options, error) { return loadSettings(cmd, explicit) }
			o, err := load()
			if err != nil {
				return err
			}
			if cmd.Name() == "serve" {
				host, _ := cmd.Flags().GetString("host")
				port, _ := cmd.Flags().GetInt("port")
				poll, _ := cmd.Flags().GetDuration("poll-interval")
				debounce, _ := cmd.Flags().GetDuration("debounce")
				return preview.Run(cmd.Context(), load, plugins.Registry(), preview.Options{Host: host, Port: port, PollInterval: poll, Debounce: debounce, Logf: a.Log.Infof})
			}
			snapshot, err := engine.Build(o, plugins.Registry())
			if err != nil {
				return err
			}
			for _, d := range snapshot.Diagnostics {
				a.Log.Warnf("%s", d)
			}
			if cmd.Name() == "validate" {
				a.Log.Infof("Validated %d output files", len(snapshot.Files))
				return nil
			}
			force, _ := cmd.Flags().GetBool("force")
			dry, _ := cmd.Flags().GetBool("dry-run")
			if err := engine.CheckDestination(o.Output, force); err != nil {
				return err
			}
			if dry {
				for _, p := range snapshot.Paths() {
					b := snapshot.Files[p]
					if _, err := fmt.Fprintf(cmd.OutOrStdout(), "write %s\t%d bytes\tsha256:%x\n", p, len(b), sha256.Sum256(b)); err != nil {
						return err
					}
				}
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "write %s\townership marker\n", engine.Marker)
				return err
			}
			if err := engine.Write(snapshot, o.Output, force); err != nil {
				return err
			}
			a.Log.Infof("Built %d files in %s", len(snapshot.Files), o.Output)
			return nil
		}
		root.AddCommand(command)
	}
	return root
}

func loadSettings(cmd *cobra.Command, explicit map[string]string) (engine.Options, error) {
	var resetErr error
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		v := f.DefValue
		if cli, ok := explicit[f.Name]; ok {
			v = cli
		}
		if err := f.Value.Set(v); err != nil {
			resetErr = err
		}
		_, f.Changed = explicit[f.Name]
	})
	if resetErr != nil {
		return engine.Options{}, resetErr
	}
	if err := config.Load(app.Name, cmd); err != nil {
		return engine.Options{}, err
	}
	var site engine.Site
	found, err := config.Section(cmd, "site", &site)
	if err != nil {
		return engine.Options{}, err
	}
	if !found {
		return engine.Options{}, fmt.Errorf("configuration requires a site document; use --config or pager.yaml")
	}
	configFile := config.Path(cmd)
	o := engine.Options{Site: site, Config: configFile}
	for name, ptr := range map[string]*string{"source-dir": &o.Source, "published-dir": &o.Published, "output-dir": &o.Output} {
		f := cmd.Flags().Lookup(name)
		p := f.Value.String()
		_, cli := explicit[name]
		if p != "" && !filepath.IsAbs(p) && !cli && f.Changed && configFile != "" {
			p = filepath.Join(filepath.Dir(configFile), p)
		}
		if p != "" {
			p, err = filepath.Abs(p)
			if err != nil {
				return o, err
			}
		}
		*ptr = p
	}
	if configFile != "" {
		o.Config, err = filepath.Abs(configFile)
	}
	return o, err
}
