package cmd

import (
	"github.com/spf13/cobra"

	"wx_channel/internal/version"
)

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: "查看工作台更新方式",
	Run: func(cmd *cobra.Command, args []string) {
		cmd.Println(version.UpdateDisabledReason)
	},
}

func init() {
	rootCmd.AddCommand(updateCmd)
}
