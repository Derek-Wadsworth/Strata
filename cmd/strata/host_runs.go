package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"text/tabwriter"

	"github.com/Derek-Wadsworth/Strata/internal/api"
)

const hostRunUsage = `usage:
  strata host run list <slug> [commit]
  strata host run show <slug> <id>
  strata host run log <slug> <id>
  strata host run rerun <slug> <id>`

func runHostRun(args []string) error {
	if len(args) == 0 {
		return errors.New(hostRunUsage)
	}
	ctx := context.Background()
	switch args[0] {
	case "list":
		if len(args) < 2 || len(args) > 3 {
			return errors.New("usage: strata host run list <slug> [commit]")
		}
		commit := ""
		if len(args) == 3 {
			commit = args[2]
		}
		return withClient(nil, func(c *api.Client) error {
			list, err := c.HostListRuns(ctx, args[1], commit)
			if err != nil {
				return err
			}
			if len(list) == 0 {
				fmt.Println("no runs")
				return nil
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
			fmt.Fprintln(w, "ID\tSTATUS\tWORKFLOW\tEVENT\tREF\tCOMMIT")
			for _, r := range list {
				sha := r.CommitSHA
				if len(sha) > 8 {
					sha = sha[:8]
				}
				fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\t%s\n", r.ID, r.Status, r.Workflow, r.Event, r.Ref, sha)
			}
			return w.Flush()
		})
	case "show":
		slug, id, err := parseRunArgs(args, "show")
		if err != nil {
			return err
		}
		return withClient(nil, func(c *api.Client) error {
			run, err := c.HostGetRun(ctx, slug, id)
			if err != nil {
				return err
			}
			fmt.Printf("#%d %s [%s]\n", run.ID, run.Workflow, run.Status)
			fmt.Printf("%s · %s · %s\n", run.Event, run.Ref, run.CommitSHA)
			if run.Required {
				fmt.Println("required: true")
			}
			return nil
		})
	case "log":
		slug, id, err := parseRunArgs(args, "log")
		if err != nil {
			return err
		}
		return withClient(nil, func(c *api.Client) error {
			log, err := c.HostRunLog(ctx, slug, id)
			if err != nil {
				return err
			}
			fmt.Print(log)
			return nil
		})
	case "rerun":
		slug, id, err := parseRunArgs(args, "rerun")
		if err != nil {
			return err
		}
		return withClient(nil, func(c *api.Client) error {
			run, err := c.HostRerun(ctx, slug, id)
			if err != nil {
				return err
			}
			sha := run.CommitSHA
			if len(sha) > 8 {
				sha = sha[:8]
			}
			fmt.Printf("queued #%d (%s on %s)\n", run.ID, run.Workflow, sha)
			return nil
		})
	default:
		return fmt.Errorf("unknown run command %q\n\n%s", args[0], hostRunUsage)
	}
}

func parseRunArgs(args []string, cmd string) (string, int64, error) {
	if len(args) != 3 {
		return "", 0, fmt.Errorf("usage: strata host run %s <slug> <id>", cmd)
	}
	id, err := strconv.ParseInt(args[2], 10, 64)
	if err != nil || id < 1 {
		return "", 0, fmt.Errorf("invalid run id %q", args[2])
	}
	return args[1], id, nil
}
