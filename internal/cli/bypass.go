// bypass.go — emergency bypass for critical apps.
//
// Firefox, VS Code and KDE (see blocker.CriticalGroups) can be put in a block
// like any other app, but they are too important to be dead for hours. The
// bypass command pauses process killing for one of those groups for
// BypassDuration, after a typing challenge. It works however the block is held
// (char lock, time lock, scheduled window), because that is its whole purpose;
// the price is the challenge. It affects only the sites named in
// blocker.BypassSites (claude.ai and chatgpt.com for firefox), and the set of groups is
// compiled in, so it can't be extended from the CLI.
package cli

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/brunodcdo/open-turkey/internal/blocker"
	"github.com/brunodcdo/open-turkey/internal/enforce"
	"github.com/brunodcdo/open-turkey/internal/lock"
	"github.com/spf13/cobra"
)

const (
	// BypassDuration is how long one successful challenge pauses killing.
	BypassDuration = 30 * time.Minute
	// BypassChars is the length of the typing challenge for a bypass.
	BypassChars = 100
)

var bypassCmd = &cobra.Command{
	Use:   "bypass [firefox|vscode|kde]",
	Short: "Pause blocking of a critical app group for 30 minutes (typing challenge)",
	Long: `Firefox, VS Code and KDE apps can be blocked, but are critical enough to keep an
emergency way out. 'bypass <group>' runs a typing challenge, then stops killing
that group's processes for 30 minutes, even while a locked, time-locked or
scheduled block lists them. The firefox bypass also lets claude.ai and
chatgpt.com through; every other site stays blocked. The groups are fixed.

With no argument, lists the groups and any running bypass.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		database, err := openDB()
		if err != nil {
			return err
		}
		defer database.Close()

		now := time.Now()
		active, err := database.ActiveBypasses(now.Unix())
		if err != nil {
			return err
		}

		if len(args) == 0 {
			for _, g := range blocker.CriticalGroups() {
				state := "no bypass running"
				if until, ok := active[g]; ok {
					state = "bypassed until " + time.Unix(until, 0).Format("15:04:05")
				}
				fmt.Printf("%-8s %s — %s\n", g, blocker.CriticalGroupDescription(g), state)
			}
			return nil
		}

		group := strings.ToLower(args[0])
		if blocker.CriticalGroupDescription(group) == "" {
			return fmt.Errorf("'%s' is not a critical group (choose from: %s)", args[0], strings.Join(blocker.CriticalGroups(), ", "))
		}

		ok, err := lock.RunChallenge(BypassChars)
		if err != nil {
			return fmt.Errorf("failed to run bypass challenge: %w", err)
		}
		if !ok {
			fmt.Println("Challenge failed. The block on", group, "stays in force.")
			os.Exit(1)
		}

		until := time.Now().Add(BypassDuration)
		if err := database.SetBypass(group, until.Unix()); err != nil {
			return err
		}
		// Apply now so the sites open immediately, not at the next daemon tick.
		if err := enforce.ApplyFromDB(database); err != nil {
			return err
		}
		fmt.Printf("%s apps won't be killed until %s.", group, until.Format("15:04"))
		if sites := blocker.BypassSites(group); len(sites) > 0 {
			fmt.Printf(" %s are reachable until then.", strings.Join(sites, " and "))
		}
		fmt.Println(" Other sites stay blocked.")
		notify("Open Turkey", fmt.Sprintf("%s bypass until %s", group, until.Format("15:04")))
		return nil
	},
}

// criticalNote returns a hint for each critical app among names (for add-app).
func criticalNote(names []string) string {
	var b strings.Builder
	seen := map[string]bool{}
	for _, n := range names {
		if g := blocker.CriticalGroup(n); g != "" && !seen[g] {
			seen[g] = true
			fmt.Fprintf(&b, "Note: '%s' is a critical app (%s). 'open-turkey bypass %s' pauses its blocking for %s after a typing challenge.\n", n, g, g, BypassDuration)
		}
	}
	return b.String()
}

func init() {
	rootCmd.AddCommand(bypassCmd)
}
