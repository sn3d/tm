package task

import (
	"context"
	"fmt"

	"github.com/fatih/color"
	"github.com/sn3d/tm/internal/app"
	"github.com/sn3d/tm/internal/client"
	"github.com/urfave/cli/v3"
)

// UnarchiveCmd is the `tm unarchive <id>` command. It does not cascade, so
// it never shows tasks that the user did not name.
var UnarchiveCmd = &cli.Command{
	Name:      "unarchive",
	Usage:     "Unarchive a task (does not cascade)",
	ArgsUsage: "<id>",
	Flags: []cli.Flag{
		app.ActorFlag,
	},
	Action: func(ctx context.Context, command *cli.Command) error {
		cfg := ctx.Value(client.CfgKey).(*client.Config)
		app.ApplyActor(cfg, command)
		c, err := app.NewClient(cfg)
		if err != nil {
			return err
		}

		arg := command.Args().First()
		if arg == "" {
			return fmt.Errorf("task ID is required, e.g. `tm unarchive 123` or `tm unarchive TM/#123`")
		}
		id, err := c.ParseRef(arg)
		if err != nil {
			return err
		}
		if err := c.UnarchiveTask(id); err != nil {
			return err
		}
		bold := color.New(color.Bold).Sprint
		fmt.Printf("%s Unarchived task %s\n", color.GreenString("✓"), bold(displayRef(c, id)))
		return nil
	},
}
