//go:build cli

package sharelink

import (
	"bufio"
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/samber/lo"
	"github.com/spf13/cobra"

	"github.com/theopenlane/core/cli/cmd"
	openlane "github.com/theopenlane/go-client"
	"github.com/theopenlane/utils/cli/tables"
)

const (
	// runIDLayout formats the start time of a run into the id naming its files and share links
	runIDLayout = "20060102-150405"

	// recipientFlag is the flag naming the address recipient-bound share links are addressed to
	recipientFlag = "recipient"
	// otherTokenFlag is the flag holding a credential of a caller that does not create the share links
	otherTokenFlag = "other-token"
	// originFlag is the flag naming the console origin allowed to read share responses cross-origin
	originFlag = "origin"
	// onlyFlag is the flag limiting the run to the named scenarios
	onlyFlag = "only"
	// cleanupFlag is the flag deleting everything the run created once it is done
	cleanupFlag = "cleanup"
	// checksFlag is the flag printing every check of the run instead of only the ones that did not pass
	checksFlag = "checks"
)

var scenariosCmd = &cobra.Command{
	Use:   "scenarios",
	Short: "upload test files, create a share link per scenario, and check how the file worker serves each one",
	Run: func(cmd *cobra.Command, _ []string) {
		err := run(cmd.Context())
		cobra.CheckErr(err)
	},
}

func init() {
	command.AddCommand(scenariosCmd)

	scenariosCmd.Flags().String(recipientFlag, "", "email address to address the recipient-bound share link to; its verification code is prompted for")
	scenariosCmd.Flags().String(otherTokenFlag, "", "token of a caller other than the one creating the share links, refused by session-bound share links")
	scenariosCmd.Flags().String(originFlag, "", "console origin allowed to read share responses cross-origin, e.g. https://console.theopenlane.io")
	scenariosCmd.Flags().StringSlice(onlyFlag, []string{}, "scenarios to run, all when empty: "+strings.Join(scenarioNames(), ", "))
	scenariosCmd.Flags().Bool(checksFlag, false, "print every check of the run, not only the ones that failed or were skipped")
	scenariosCmd.Flags().Bool(cleanupFlag, false, "delete the share links, files, and evidence created by the run once it is done")
}

// scenarioNames returns the name of every scenario
func scenarioNames() []string {
	return lo.Map(scenarios, func(s scenario, _ int) string { return s.name })
}

// selectedScenarios returns the scenarios named by the only flag, or every scenario when none is named
func selectedScenarios() ([]scenario, error) {
	only := lo.Uniq(cmd.Config.Strings(onlyFlag))
	if len(only) == 0 {
		return scenarios, nil
	}

	selected := lo.Filter(scenarios, func(s scenario, _ int) bool { return lo.Contains(only, s.name) })
	if len(selected) != len(only) {
		return nil, ErrUnknownScenario
	}

	return selected, nil
}

// creatorCredentials returns the credential the cli client authenticates with, which is the one the share links are
// created under: the token given on the command line, or the login kept in the keyring
func creatorCredentials(ctx context.Context) (openlane.Authorization, error) {
	if token := lo.CoalesceOrEmpty(cmd.Config.String("token"), cmd.Config.String("pat"), cmd.Config.String("jwt")); token != "" {
		return openlane.Authorization{BearerToken: token}, nil
	}

	token, session, err := cmd.GetTokenFromKeyring(ctx)
	if err != nil {
		return openlane.Authorization{}, err
	}

	return openlane.Authorization{BearerToken: token.AccessToken, Session: session}, nil
}

// run uploads the test files, runs the selected scenarios against the file worker, and reports every check
func run(ctx context.Context) error {
	selected, err := selectedScenarios()
	cobra.CheckErr(err)

	// attempt to setup with token, otherwise fall back to JWT with session
	client, err := cmd.TokenAuth(ctx, cmd.Config)
	if err != nil || client == nil {
		// setup http client
		client, err = cmd.SetupClientWithAuth(ctx)
		cobra.CheckErr(err)
		defer cmd.StoreSessionCookies(client)
	}

	// read after the client is set up, which refreshes an expired login
	creator, err := creatorCredentials(ctx)
	cobra.CheckErr(err)

	runID := time.Now().UTC().Format(runIDLayout)

	files, err := newFixtures(runID)
	cobra.CheckErr(err)

	worker, err := newWorker()
	cobra.CheckErr(err)

	r := &runner{
		client:     client,
		worker:     worker,
		creator:    creator,
		otherToken: cmd.Config.String(otherTokenFlag),
		recipient:  cmd.Config.String(recipientFlag),
		origin:     cmd.Config.String(originFlag),
		runID:      runID,
		files:      files,
		input:      bufio.NewReader(command.InOrStdin()),
		prompts:    command.ErrOrStderr(),
	}

	err = r.upload(ctx)
	cobra.CheckErr(err)

	for _, s := range selected {
		r.scenario = s.name

		log.Info().Str("scenario", s.name).Msg("running share link scenario")

		if err := s.run(ctx, r); err != nil {
			r.record("scenario", "completed", err.Error(), outcomeFail)
		}
	}

	if cmd.Config.Bool(cleanupFlag) {
		r.cleanup(ctx)
	}

	return r.report()
}

// report prints the share links and the checks that did not pass, or every check when asked to, and fails when any
// check did not hold
func (r *runner) report() error {
	if strings.EqualFold(cmd.OutputFormat, cmd.JSONOutput) {
		s, err := json.Marshal(struct {
			Links   []link   `json:"links"`
			Results []result `json:"results"`
		}{Links: r.links, Results: r.results})
		cobra.CheckErr(err)

		err = cmd.JSONPrint(s)
		cobra.CheckErr(err)
	} else {
		r.tableOutput()
	}

	if lo.SomeBy(r.results, func(res result) bool { return res.Outcome == outcomeFail }) {
		return ErrScenariosFailed
	}

	return nil
}

// tableOutput prints the share links, then the checks that did not pass or every check when asked to, in a table format
func (r *runner) tableOutput() {
	linkWriter := tables.NewTableWriter(command.OutOrStdout(), "Scenario", "ID", "URL")
	for _, l := range r.links {
		linkWriter.AddRow(l.Scenario, l.ID, l.URL)
	}

	linkWriter.Render()

	shown := r.results
	if !cmd.Config.Bool(checksFlag) {
		shown = lo.Filter(r.results, func(res result, _ int) bool { return res.Outcome != outcomePass })
	}

	if len(shown) == 0 {
		return
	}

	resultWriter := tables.NewTableWriter(command.OutOrStdout(), "Scenario", "Step", "Expected", "Actual", "Outcome")
	for _, res := range shown {
		resultWriter.AddRow(res.Scenario, res.Step, res.Expected, res.Actual, res.Outcome)
	}

	resultWriter.Render()
}
