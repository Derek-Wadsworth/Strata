package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/Derek-Wadsworth/Strata/internal/api"
	"github.com/Derek-Wadsworth/Strata/internal/host"
)

const hostMRUsage = `usage:
  strata host mr list <slug>
  strata host mr create <slug> <source> <target> <title> [description]
  strata host mr show <slug> <number>
  strata host mr diff <slug> <number>
  strata host mr comments <slug> <number>
  strata host mr comment <slug> <number> <body...>
  strata host mr conflicts <slug> <number>
  strata host mr resolve <slug> <number> --take target|source
  strata host mr merge <slug> <number> [--squash]`

// runHostMember handles "strata host member add <slug> <username>".
func runHostMember(args []string) error {
	if len(args) != 3 || args[0] != "add" {
		return errors.New("usage: strata host member add <slug> <username>")
	}
	return withClient(nil, func(c *api.Client) error {
		if err := c.HostAddMember(context.Background(), args[1], args[2]); err != nil {
			return err
		}
		fmt.Printf("added %s to %s\n", args[2], args[1])
		return nil
	})
}

// runHostMR handles "strata host mr ...".
func runHostMR(args []string) error {
	if len(args) == 0 {
		return errors.New(hostMRUsage)
	}
	ctx := context.Background()
	switch args[0] {
	case "list":
		if len(args) != 2 {
			return errors.New("usage: strata host mr list <slug>")
		}
		return withClient(nil, func(c *api.Client) error {
			res, err := c.HostListMRs(ctx, args[1])
			if err != nil {
				return err
			}
			if res.Cached {
				fmt.Println("offline: showing the last known list")
			}
			if len(res.Items) == 0 {
				fmt.Println("no merge requests")
				return nil
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
			fmt.Fprintln(w, "NUMBER\tSTATE\tSOURCE\tTARGET\tTITLE")
			for _, mr := range res.Items {
				fmt.Fprintf(w, "!%d\t%s\t%s\t%s\t%s\n", mr.Number, mr.State, mr.SourceBranch, mr.TargetBranch, mr.Title)
			}
			return w.Flush()
		})
	case "create":
		if len(args) < 5 {
			return errors.New("usage: strata host mr create <slug> <source> <target> <title> [description]")
		}
		desc := ""
		if len(args) >= 6 {
			desc = strings.Join(args[5:], " ")
		}
		return withClient(nil, func(c *api.Client) error {
			mr, err := c.HostCreateMR(ctx, args[1], host.MRInput{
				Source: args[2], Target: args[3], Title: args[4], Description: desc,
			})
			if err != nil {
				return err
			}
			fmt.Printf("opened !%d: %s (%s → %s)\n", mr.Number, mr.Title, mr.SourceBranch, mr.TargetBranch)
			return nil
		})
	case "show":
		slug, number, err := parseHostMRArgs(args, "show")
		if err != nil {
			return err
		}
		return withClient(nil, func(c *api.Client) error {
			mr, err := c.HostGetMR(ctx, slug, number)
			if err != nil {
				return err
			}
			fmt.Printf("!%d %s [%s]\n", mr.Number, mr.Title, mr.State)
			fmt.Printf("%s → %s · %s\n", mr.SourceBranch, mr.TargetBranch, mr.Author)
			if mr.State == "open" {
				fmt.Printf("mergeable: %t\n", mr.Mergeable)
			}
			if mr.MergeCommit != "" {
				fmt.Printf("merge commit: %s\n", mr.MergeCommit)
			}
			if mr.Description != "" {
				fmt.Printf("\n%s\n", mr.Description)
			}
			return nil
		})
	case "diff":
		slug, number, err := parseHostMRArgs(args, "diff")
		if err != nil {
			return err
		}
		return withClient(nil, func(c *api.Client) error {
			diff, err := c.HostMRDiff(ctx, slug, number)
			if err != nil {
				return err
			}
			fmt.Print(diff)
			return nil
		})
	case "comments":
		slug, number, err := parseHostMRArgs(args, "comments")
		if err != nil {
			return err
		}
		return withClient(nil, func(c *api.Client) error {
			comments, err := c.HostListMRComments(ctx, slug, number)
			if err != nil {
				return err
			}
			if len(comments) == 0 {
				fmt.Println("no comments")
				return nil
			}
			for _, cm := range comments {
				fmt.Printf("%s  %s\n  %s\n\n", cm.Author, cm.CreatedAt.Local().Format("2006-01-02 15:04"), cm.Body)
			}
			return nil
		})
	case "comment":
		if len(args) < 4 {
			return errors.New("usage: strata host mr comment <slug> <number> <body...>")
		}
		number, err := parseMRNumber(args[2])
		if err != nil {
			return err
		}
		body := strings.Join(args[3:], " ")
		return withClient(nil, func(c *api.Client) error {
			res, err := c.HostAddMRComment(ctx, args[1], number, body)
			if err != nil {
				return err
			}
			if res.Queued {
				fmt.Println("offline: comment queued. It posts when the Strata app is running and online.")
				return nil
			}
			fmt.Printf("commented on !%d\n", number)
			return nil
		})
	case "conflicts":
		slug, number, err := parseHostMRArgs(args, "conflicts")
		if err != nil {
			return err
		}
		return withClient(nil, func(c *api.Client) error {
			rep, err := c.HostMRConflicts(ctx, slug, number)
			if err != nil {
				return err
			}
			printConflicts(rep)
			return nil
		})
	case "resolve":
		if len(args) != 5 || args[3] != "--take" || (args[4] != "target" && args[4] != "source") {
			return errors.New("usage: strata host mr resolve <slug> <number> --take target|source\n" +
				"(edit individual hunks in the Strata app)")
		}
		number, err := parseMRNumber(args[2])
		if err != nil {
			return err
		}
		return withClient(nil, func(c *api.Client) error {
			rep, err := c.HostMRConflicts(ctx, args[1], number)
			if err != nil {
				return err
			}
			if rep.Clean {
				fmt.Println("no conflicts")
				return nil
			}
			mr, err := c.HostResolveMR(ctx, args[1], number, takeSide(rep, args[4]))
			if err != nil {
				return err
			}
			fmt.Printf("resolved %d file(s) taking %s; !%d mergeable: %t\n", len(rep.Files), args[4], mr.Number, mr.Mergeable)
			return nil
		})
	case "merge":
		slug, number, squash, err := parseHostMergeArgs(args)
		if err != nil {
			return err
		}
		return withClient(nil, func(c *api.Client) error {
			mr, err := c.HostMergeMR(ctx, slug, number, squash)
			if err != nil {
				return err
			}
			if squash {
				fmt.Printf("squash-merged !%d into %s", mr.Number, mr.TargetBranch)
			} else {
				fmt.Printf("merged !%d into %s", mr.Number, mr.TargetBranch)
			}
			if mr.MergeCommit != "" {
				fmt.Printf(" (%s)", mr.MergeCommit)
			}
			fmt.Println()
			return nil
		})
	default:
		return fmt.Errorf("unknown mr command %q\n\n%s", args[0], hostMRUsage)
	}
}

// takeSide builds a resolution that keeps one side everywhere: every hunk of
// every text file, and the whole file for binary and delete-vs-modify conflicts.
func takeSide(rep host.ConflictReport, side string) host.ResolveInput {
	in := host.ResolveInput{Source: rep.Source, Target: rep.Target}
	for _, f := range rep.Files {
		fr := host.FileResolution{Path: f.Path}
		if f.Kind == host.ConflictText {
			for range f.Hunks {
				fr.Hunks = append(fr.Hunks, host.HunkChoice{Choice: side})
			}
		} else {
			fr.Side = side
		}
		in.Files = append(in.Files, fr)
	}
	return in
}

func printConflicts(rep host.ConflictReport) {
	if rep.Clean {
		fmt.Println("no conflicts")
		return
	}
	for _, f := range rep.Files {
		if f.Kind != host.ConflictText {
			fmt.Printf("%s  (whole file: %s)\n", f.Path, f.Reason)
			continue
		}
		fmt.Printf("%s  (%d conflict(s))\n", f.Path, len(f.Hunks))
		for _, h := range f.Hunks {
			fmt.Printf("  #%d\n    target:\n%s\n    source:\n%s\n", h.Index+1, indentLines(h.Target), indentLines(h.Source))
		}
	}
}

func indentLines(s string) string {
	if s == "" {
		return "      (no lines)"
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = "      " + l
	}
	return strings.Join(lines, "\n")
}

// parseHostMRArgs expects: <cmd> <slug> <number>.
func parseHostMRArgs(args []string, cmd string) (string, int, error) {
	if len(args) != 3 {
		return "", 0, fmt.Errorf("usage: strata host mr %s <slug> <number>", cmd)
	}
	number, err := parseMRNumber(args[2])
	if err != nil {
		return "", 0, err
	}
	return args[1], number, nil
}

// parseHostMergeArgs expects: merge <slug> <number> [--squash].
func parseHostMergeArgs(args []string) (string, int, bool, error) {
	if len(args) < 3 || len(args) > 4 {
		return "", 0, false, errors.New("usage: strata host mr merge <slug> <number> [--squash]")
	}
	number, err := parseMRNumber(args[2])
	if err != nil {
		return "", 0, false, err
	}
	squash := false
	if len(args) == 4 {
		if args[3] != "--squash" {
			return "", 0, false, errors.New("usage: strata host mr merge <slug> <number> [--squash]")
		}
		squash = true
	}
	return args[1], number, squash, nil
}

// parseMRNumber accepts "3" or "!3".
func parseMRNumber(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(s), "!"))
	if err != nil || n < 1 {
		return 0, fmt.Errorf("invalid merge request number %q", s)
	}
	return n, nil
}
