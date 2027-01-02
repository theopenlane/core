//go:build ignore

// Package main suspends or reactivates a user through the api with a system admin token
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	openlane "github.com/theopenlane/go-client"
	"github.com/theopenlane/go-client/graphclient"
	"github.com/urfave/cli/v3"

	"github.com/theopenlane/core/common/enums"
)

// main is the entry point for the suspend-user cli
func main() {
	if err := app().Run(context.Background(), os.Args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// app builds the suspend-user command and its flags
func app() *cli.Command {
	return &cli.Command{
		Name:  "suspend-user",
		Usage: "suspend or reactivate a user by their user setting id",
		Flags: []cli.Flag{
			&cli.StringFlag{
				Name:    "host",
				Value:   "http://localhost:17608",
				Usage:   "api host url",
				Sources: cli.EnvVars("OPENLANE_HOST"),
			},
			&cli.StringFlag{
				Name:     "token",
				Usage:    "system admin token",
				Sources:  cli.EnvVars("OPENLANE_TOKEN"),
				Required: true,
			},
			&cli.StringFlag{
				Name:     "setting-id",
				Usage:    "id of the user setting to update",
				Required: true,
			},
			&cli.BoolFlag{
				Name:  "reactivate",
				Usage: "set the user back to active instead of suspending",
			},
		},
		Action: run,
	}
}

// run updates the status on the user setting
func run(ctx context.Context, c *cli.Command) error {
	client, err := openlane.New(
		openlane.WithAPIToken(c.String("token")),
		openlane.WithBaseURL(c.String("host")),
	)
	if err != nil {
		return err
	}

	input := graphclient.UpdateUserSettingInput{
		Status:      new(enums.UserStatusSuspended),
		SuspendedAt: new(time.Now()),
	}

	if c.Bool("reactivate") {
		input = graphclient.UpdateUserSettingInput{
			Status:           new(enums.UserStatusActive),
			ClearSuspendedAt: new(true),
		}
	}

	out, err := client.UpdateUserSetting(ctx, c.String("setting-id"), input)
	if err != nil {
		return err
	}

	fmt.Printf("user setting %s status is now %s\n", out.UpdateUserSetting.UserSetting.ID, out.UpdateUserSetting.UserSetting.Status)

	return nil
}
