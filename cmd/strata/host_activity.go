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
)

func runHostActivity(args []string) error {
	// strata host activity [slug] [--limit N]
	slug := ""
	limit := 30
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--limit":
			if i+1 >= len(args) {
				return errors.New("usage: strata host activity [slug] [--limit N]")
			}
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 1 {
				return fmt.Errorf("invalid limit %q", args[i+1])
			}
			limit = n
			i++
		case slug == "" && !strings.HasPrefix(args[i], "-"):
			slug = args[i]
		default:
			return errors.New("usage: strata host activity [slug] [--limit N]")
		}
	}
	return withClient(nil, func(c *api.Client) error {
		list, err := c.HostListActivity(context.Background(), slug, limit)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			fmt.Println("no activity")
			return nil
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "WHEN\tPROJECT\tKIND\tSUMMARY")
		for _, e := range list {
			when := e.CreatedAt.Local().Format("2006-01-02 15:04")
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", when, e.Project, e.Kind, e.Summary)
		}
		return w.Flush()
	})
}
