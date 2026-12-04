package app

import (
	"github.com/sn3d/tm/internal/client"
	"github.com/urfave/cli/v3"
)

// ActorFlag is the --actor flag for commands that change data.
// Use it with ApplyActor.
var ActorFlag = &cli.StringFlag{
	Name:  "actor",
	Usage: "Actor name recorded on every journal event this command emits (overrides taskmanager.yaml and $USER).",
}

// ApplyActor copies a non-empty --actor value into cfg.Actor.
// Call it before NewClient, or journal events get the old actor.
func ApplyActor(cfg *client.Config, command *cli.Command) {
	if v := command.String("actor"); v != "" {
		cfg.Actor = v
	}
}
