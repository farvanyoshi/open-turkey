// guard.go — hidden "guard" command: repair and start Open Turkey's systemd
// units. Run by the watchdog timer and by "make install" (see internal/guard).
package cli

import (
	"github.com/brunodcdo/open-turkey/internal/guard"
	"github.com/spf13/cobra"
)

var guardCmd = &cobra.Command{
	Use:    "guard",
	Short:  "Internal: ensure the systemd units exist, are enabled and running",
	Hidden: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return guard.Ensure()
	},
}

func init() {
	rootCmd.AddCommand(guardCmd)
}
