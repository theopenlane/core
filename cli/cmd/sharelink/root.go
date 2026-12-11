//go:build cli

package sharelink

import (
	"github.com/spf13/cobra"

	"github.com/theopenlane/core/cli/cmd"
)

// command represents the base sharelink command when called without any subcommands
var command = &cobra.Command{
	Use:   "sharelink",
	Short: "the subcommands for working with share links",
}

func init() {
	cmd.RootCmd.AddCommand(command)
}
