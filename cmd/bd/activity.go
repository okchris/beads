package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"
	"github.com/steveyegge/beads/internal/storage/dolt"
	"github.com/steveyegge/beads/internal/types"
	"github.com/steveyegge/beads/internal/ui"
)

var activityCmd = &cobra.Command{
	Use:     "activity",
	GroupID: "views",
	Short:   "Show event timeline across all issues",
	Long: `Show a chronological event timeline across all issues.

Displays recent activity like issue creation, status changes, comments,
dependency changes, and more. Filterable by event type, actor, issue,
and date range. Supports server-side aggregation for summaries.

Examples:
  bd activity                             # Show recent activity (last 50 events)
  bd activity --limit 100                 # Show last 100 events
  bd activity --type created              # Show only creation events
  bd activity --type status_changed,closed # Show status changes and closures
  bd activity --actor alice               # Show activity by a specific actor
  bd activity --issue bd-abc              # Show activity for a specific issue
  bd activity --since -24h                # Activity in the last 24 hours
  bd activity --since 2024-01-01          # Activity since a date
  bd activity --summary                   # Aggregated summary by event type
  bd activity --summary --by actor        # Summary grouped by actor
  bd activity --summary --by day          # Summary grouped by day
`,
	Run: runActivity,
}

func init() {
	activityCmd.Flags().StringSlice("type", nil, "Filter by event type (created, closed, status_changed, commented, etc.)")
	activityCmd.Flags().String("actor", "", "Filter by actor name")
	activityCmd.Flags().String("issue", "", "Filter by issue ID")
	activityCmd.Flags().String("since", "", "Show events after this time (date, duration like -24h, or natural language)")
	activityCmd.Flags().String("until", "", "Show events before this time")
	activityCmd.Flags().Int("limit", 50, "Maximum number of events to show")
	activityCmd.Flags().Int("offset", 0, "Skip first N events (for pagination)")
	activityCmd.Flags().Bool("summary", false, "Show aggregated summary instead of individual events")
	activityCmd.Flags().String("by", "type", "Aggregation grouping for --summary: type, actor, or day")

	rootCmd.AddCommand(activityCmd)
}

func runActivity(cmd *cobra.Command, args []string) {
	ctx := rootCtx

	if err := ensureDirectMode(""); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	s := getStore()
	if s == nil {
		fmt.Fprintf(os.Stderr, "Error: no storage available\n")
		os.Exit(1)
	}

	summaryMode, _ := cmd.Flags().GetBool("summary")

	// Parse time filters
	var since, until *time.Time
	if sinceStr, _ := cmd.Flags().GetString("since"); sinceStr != "" {
		t, err := parseTimeFlag(sinceStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error parsing --since: %v\n", err)
			os.Exit(1)
		}
		since = &t
	}
	if untilStr, _ := cmd.Flags().GetString("until"); untilStr != "" {
		t, err := parseTimeFlag(untilStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error parsing --until: %v\n", err)
			os.Exit(1)
		}
		until = &t
	}

	if summaryMode {
		groupBy, _ := cmd.Flags().GetString("by")
		runActivitySummary(ctx, s, groupBy, since, until)
		return
	}

	// Build event filter
	filter := types.EventFilter{}
	if eventTypes, _ := cmd.Flags().GetStringSlice("type"); len(eventTypes) > 0 {
		for _, et := range eventTypes {
			filter.EventTypes = append(filter.EventTypes, types.EventType(et))
		}
	}
	if actorFlag, _ := cmd.Flags().GetString("actor"); actorFlag != "" {
		filter.Actor = actorFlag
	}
	if issueID, _ := cmd.Flags().GetString("issue"); issueID != "" {
		filter.IssueID = issueID
	}
	filter.Since = since
	filter.Until = until
	filter.Limit, _ = cmd.Flags().GetInt("limit")
	filter.Offset, _ = cmd.Flags().GetInt("offset")

	events, err := s.SearchEvents(ctx, filter)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	if jsonOutput {
		outputJSON(events)
		return
	}

	if len(events) == 0 {
		fmt.Println("No activity found matching filters.")
		return
	}

	// Render timeline
	for _, event := range events {
		renderEventLine(event)
	}

	if len(events) == filter.Limit {
		fmt.Fprintf(os.Stderr, "\n(showing %d events, use --limit or --offset for more)\n", filter.Limit)
	}
}

func runActivitySummary(ctx context.Context, s *dolt.DoltStore, groupBy string, since, until *time.Time) {
	var aggs []*types.EventAggregation
	var err error
	var label string

	switch groupBy {
	case "type":
		aggs, err = s.AggregateEventsByType(ctx, since, until)
		label = "Event Type"
	case "actor":
		aggs, err = s.AggregateEventsByActor(ctx, since, until)
		label = "Actor"
	case "day":
		aggs, err = s.AggregateEventsByDay(ctx, since, until)
		label = "Day"
	default:
		fmt.Fprintf(os.Stderr, "Error: --by must be one of: type, actor, day\n")
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	if jsonOutput {
		outputJSON(aggs)
		return
	}

	if len(aggs) == 0 {
		fmt.Println("No activity found matching filters.")
		return
	}

	// Calculate total for header
	total := 0
	for _, a := range aggs {
		total += a.Count
	}

	fmt.Printf("Activity Summary (by %s) — %d total events\n\n", label, total)
	for _, a := range aggs {
		fmt.Printf("  %-25s %d\n", a.Key, a.Count)
	}
}

// renderEventLine renders a single event in the terminal timeline format
func renderEventLine(event *types.Event) {
	timestamp := event.CreatedAt.Format("2006-01-02 15:04")
	icon := eventTypeIcon(event.EventType)
	desc := eventDescription(event)

	// Format: timestamp  icon  issue_id  description  (actor)
	fmt.Printf("%s  %s  %s  %s  %s\n",
		ui.RenderMuted(timestamp),
		icon,
		ui.RenderID(event.IssueID),
		desc,
		ui.RenderMuted("("+event.Actor+")"),
	)
}

// eventTypeIcon returns a visual icon for each event type
func eventTypeIcon(et types.EventType) string {
	switch et {
	case types.EventCreated:
		return ui.RenderPass("+")
	case types.EventClosed:
		return ui.RenderFail("x")
	case types.EventReopened:
		return ui.RenderWarn("~")
	case types.EventStatusChanged:
		return ui.RenderAccent(">")
	case types.EventCommented:
		return ui.RenderMuted("#")
	case types.EventUpdated:
		return ui.RenderMuted("~")
	case types.EventDependencyAdded:
		return ui.RenderAccent("+")
	case types.EventDependencyRemoved:
		return ui.RenderWarn("-")
	case types.EventLabelAdded:
		return ui.RenderAccent("@")
	case types.EventLabelRemoved:
		return ui.RenderWarn("@")
	case types.EventCompacted:
		return ui.RenderMuted("*")
	default:
		return ui.RenderMuted("?")
	}
}

// eventDescription returns a human-readable description of the event
func eventDescription(event *types.Event) string {
	switch event.EventType {
	case types.EventCreated:
		return "created"
	case types.EventClosed:
		if event.NewValue != nil && *event.NewValue != "" {
			return fmt.Sprintf("closed (%s)", *event.NewValue)
		}
		return "closed"
	case types.EventReopened:
		return "reopened"
	case types.EventStatusChanged:
		if event.OldValue != nil && event.NewValue != nil {
			return fmt.Sprintf("%s -> %s", *event.OldValue, *event.NewValue)
		}
		return "status changed"
	case types.EventCommented:
		if event.Comment != nil {
			text := *event.Comment
			if len(text) > 60 {
				text = text[:57] + "..."
			}
			return fmt.Sprintf("commented: %s", text)
		}
		return "commented"
	case types.EventUpdated:
		if event.OldValue != nil && event.NewValue != nil {
			return fmt.Sprintf("updated: %s -> %s", *event.OldValue, *event.NewValue)
		}
		return "updated"
	case types.EventDependencyAdded:
		if event.NewValue != nil {
			return fmt.Sprintf("depends on %s", *event.NewValue)
		}
		return "dependency added"
	case types.EventDependencyRemoved:
		if event.OldValue != nil {
			return fmt.Sprintf("removed dep %s", *event.OldValue)
		}
		return "dependency removed"
	case types.EventLabelAdded:
		if event.NewValue != nil {
			return fmt.Sprintf("label +%s", *event.NewValue)
		}
		return "label added"
	case types.EventLabelRemoved:
		if event.OldValue != nil {
			return fmt.Sprintf("label -%s", *event.OldValue)
		}
		return "label removed"
	case types.EventCompacted:
		return "compacted"
	default:
		return string(event.EventType)
	}
}
