package cli

import (
	"github.com/spf13/cobra"

	"github.com/AlfrescoLabs/openarch-app/internal/output"
	"github.com/AlfrescoLabs/openarch-app/internal/setup"
)

func newSyncCmd(app *App) *cobra.Command {
	var dir string
	opts := setup.SyncOptions{Timeout: 1800}
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Read the filesystem and CMIS sources into App for OpenArch",
		Long: `Start a sync of each connector source (init --cmis-env, --filesystem, or both,
or init --sources) and wait until it ends. The sync reads every document of
the CMIS repository and every file of the folder, and the stack makes the
embeddings of new and changed ones. Nothing syncs by itself: run sync again
after a change.

sync calls the sync API of the running stack, with the account in .env.local:
port 9096, and port 9097 for the filesystem source of a setup that has both.
A setup of --sources has one port for each source, from 9096 on, and sync
reads the sources in the order of the file. --source <id> syncs one source
(cmis or filesystem in a setup of --cmis-env and --filesystem).

It prints the counts of each job, CMIS first. JSON output is an object for
one source and an array for more. Exit code 4 means a job failed, a file
failed, or a job still runs after --timeout seconds.`,
		Example: `  openarch app sync
  openarch app sync --source contracts
  openarch app sync --dir ./my-app --output json`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := app.openSetup(dir)
			if err != nil {
				return err
			}
			res, err := setup.Sync(cmd.Context(), app.setupEnv(), s, opts)
			if err != nil {
				return err
			}
			if err := app.Printer.Print(res); err != nil {
				return err
			}
			if !res.OK() {
				return output.Exit(output.ExitUnhealthy, "the sync failed")
			}
			return nil
		},
	}
	addDirFlag(cmd, &dir)
	cmd.Flags().StringVar(&opts.Source, "source", "", "id of the one source to sync")
	cmd.Flags().IntVar(&opts.Timeout, "timeout", opts.Timeout, "seconds to wait for the sync job")
	return cmd
}
