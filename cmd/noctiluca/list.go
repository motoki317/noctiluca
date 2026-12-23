package main

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/pkg/util/output"
)

const listTimeLayout = "2006-01-02 15:04 MST"

// Tabs separate the table cells in row and detail.
type listItem struct {
	id                int64
	row, detail, text string
}

func newAlarmCommand(configPath *string) *cobra.Command {
	const columns = "NEXT RUN\tID\tREPEATS"
	return newListCommand(configPath, "alarm", "Inspect the agent's alarms", columns+"\tPROMPT", columns,
		func(ctx context.Context, db *sql.DB) ([]listItem, error) {
			alarms, err := repository.NewScheduleRepository(db).ListAlarms(ctx)
			if err != nil {
				return nil, err
			}
			items := make([]listItem, len(alarms))
			for i, alarm := range alarms {
				zone := time.Local
				if alarm.Cron != "" {
					if zone, err = time.LoadLocation(alarm.TZ); err != nil {
						return nil, err
					}
				}
				cells := fmt.Sprintf("%s\t%d\t%s", alarm.NextRun.In(zone).Format(listTimeLayout), alarm.ID, output.Excerpt(alarm.Cron))
				items[i] = listItem{alarm.ID, cells + "\t" + output.Excerpt(alarm.Prompt), cells, alarm.Prompt}
			}
			return items, nil
		})
}

func newWatchCommand(configPath *string) *cobra.Command {
	const columns = "DEADLINE\tID"
	return newListCommand(configPath, "watch", "Inspect the agent's running watches", columns+"\tCOMMAND", columns+"\tDIRECTORY",
		func(ctx context.Context, db *sql.DB) ([]listItem, error) {
			watches, err := repository.NewWatchRepository(db).Unfinished(ctx)
			if err != nil {
				return nil, err
			}
			items := make([]listItem, len(watches))
			for i, watch := range watches {
				cells := fmt.Sprintf("%s\t%d\t", watch.Deadline.Local().Format(listTimeLayout), watch.ID)
				items[i] = listItem{watch.ID, cells + output.Excerpt(watch.Command), cells + watch.CWD, watch.Command}
			}
			return items, nil
		})
}

func newListCommand(configPath *string, name, short, rowHeader, detailHeader string, load func(context.Context, *sql.DB) ([]listItem, error)) *cobra.Command {
	parent := &cobra.Command{
		Use: name, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	parent.AddCommand(&cobra.Command{
		Use:   "list [ID]",
		Short: "List all, soonest first, or show one in full",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return readDatabase(*configPath, func(db *sql.DB) error {
				items, err := load(cmd.Context(), db)
				if err != nil {
					return err
				}
				table := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
				if len(args) == 0 {
					fmt.Fprintln(table, rowHeader)
					for _, item := range items {
						fmt.Fprintln(table, item.row)
					}
					return table.Flush()
				}
				for _, item := range items {
					if strconv.FormatInt(item.id, 10) != args[0] {
						continue
					}
					fmt.Fprintf(table, "%s\n%s\n", detailHeader, item.detail)
					if err := table.Flush(); err != nil {
						return err
					}
					_, err := fmt.Fprintf(cmd.OutOrStdout(), "\n%s\n", item.text)
					return err
				}
				return fmt.Errorf("no %s with ID %s", name, args[0])
			})
		},
	})
	return parent
}

func readDatabase(configPath string, read func(*sql.DB) error) error {
	config, err := loadConfig(configPath)
	if err != nil {
		return err
	}
	db, err := repository.OpenReadOnly(config.Database)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := read(db); err != nil {
		return fmt.Errorf("database %s: %w", config.Database.Path, err)
	}
	return nil
}
