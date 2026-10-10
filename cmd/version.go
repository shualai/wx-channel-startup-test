package cmd

import (
	"wx_channel/internal/version"

	"github.com/spf13/cobra"
)

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "打印版本信息",
	Run: func(cmd *cobra.Command, args []string) {
		cmd.Printf("视频号下载工作台 v%s\n作者：%s\n", version.Current, version.Author)
	},
}

func init() {
	rootCmd.AddCommand(versionCmd)
}
