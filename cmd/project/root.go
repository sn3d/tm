// Package project holds the `tm project` subcommands, which manage the
// projects themselves.
package project

import "github.com/urfave/cli/v3"

var Cmd = &cli.Command{
	Name:  "project",
	Usage: "Manage projects in the current instance",
	Commands: []*cli.Command{
		listCmd,
		newCmd,
		renameCmd,
		archiveCmd,
		showCmd,
	},
}
