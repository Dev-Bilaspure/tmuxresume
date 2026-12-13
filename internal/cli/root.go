package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func Execute(version string) int {
	self, _ := os.Executable()
	a := &app{
		self:        self,
		in:          os.Stdin,
		out:         os.Stdout,
		errOut:      os.Stderr,
		interactive: term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())),
		style:       styleFor(os.Stdout),
	}
	if err := newRoot(a, version).Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "tmuxresume:", err)
		return 1
	}
	return 0
}

func newRoot(a *app, version string) *cobra.Command {
	a.version = version
	var socketName, socketPath string
	root := &cobra.Command{
		Use:           "tmuxresume",
		Short:         "Record tmux sessions and bring them back after a restart",
		Long:          "tmuxresume records your tmux sessions (windows, panes, directories and the Claude Code,\nCodex and OpenCode conversations running in them) and rebuilds them after a reboot.",
		Version:       version,
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if p := cmd.Parent(); p != nil && p.Name() == "completion" {
				return nil
			}
			return a.setup(socketName, socketPath)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !a.interactive {
				return a.list()
			}
			return a.pick()
		},
	}
	root.PersistentFlags().StringVarP(&socketName, "socket-name", "L", "", "tmux socket name, as in tmux -L")
	root.PersistentFlags().StringVarP(&socketPath, "socket-path", "S", "", "tmux socket path, as in tmux -S")
	_ = root.RegisterFlagCompletionFunc("socket-name", completeSockets)
	root.AddCommand(
		lsCmd(a), showCmd(a), resumeCmd(a), reopenCmd(a), saveCmd(a), historyCmd(a), forgetCmd(a),
		trackCmd(a, true), trackCmd(a, false), importCmd(a), initCmd(a), doctorCmd(a), watchCmd(a), popupCmd(a), startPaneCmd(a),
	)
	return root
}
