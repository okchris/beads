//go:build cgo

package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/steveyegge/beads/internal/types"
)

func TestActivityCommand(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	testDB := filepath.Join(tmpDir, ".beads", "beads.db")
	s := newTestStore(t, testDB)
	ctx := context.Background()

	// Create test data
	for i, id := range []string{"test-act-1", "test-act-2", "test-act-3"} {
		issue := &types.Issue{
			ID:        id,
			Title:     "Activity Test Issue " + id,
			Status:    types.StatusOpen,
			Priority:  i,
			IssueType: types.TypeTask,
		}
		if err := s.CreateIssue(ctx, issue, "alice"); err != nil {
			t.Fatalf("Failed to create issue: %v", err)
		}
	}

	// Add some comments
	if _, err := s.AddIssueComment(ctx, "test-act-1", "bob", "A comment"); err != nil {
		t.Fatalf("Failed to add comment: %v", err)
	}

	// Close an issue
	if err := s.CloseIssue(ctx, "test-act-2", "done", "alice", ""); err != nil {
		t.Fatalf("Failed to close issue: %v", err)
	}

	t.Run("SearchEvents_NoFilter", func(t *testing.T) {
		events, err := s.SearchEvents(ctx, types.EventFilter{})
		if err != nil {
			t.Fatalf("SearchEvents failed: %v", err)
		}
		// At least: 3 created + 1 commented + 1 closed + 1 status_changed
		if len(events) < 5 {
			t.Errorf("expected at least 5 events, got %d", len(events))
		}
	})

	t.Run("SearchEvents_FilterByType", func(t *testing.T) {
		events, err := s.SearchEvents(ctx, types.EventFilter{
			EventTypes: []types.EventType{types.EventCreated},
		})
		if err != nil {
			t.Fatalf("SearchEvents failed: %v", err)
		}
		if len(events) != 3 {
			t.Errorf("expected 3 created events, got %d", len(events))
		}
	})

	t.Run("SearchEvents_FilterByActor", func(t *testing.T) {
		events, err := s.SearchEvents(ctx, types.EventFilter{
			Actor: "bob",
		})
		if err != nil {
			t.Fatalf("SearchEvents failed: %v", err)
		}
		if len(events) != 1 {
			t.Errorf("expected 1 event by bob, got %d", len(events))
		}
	})

	t.Run("SearchEvents_FilterByIssue", func(t *testing.T) {
		events, err := s.SearchEvents(ctx, types.EventFilter{
			IssueID: "test-act-1",
		})
		if err != nil {
			t.Fatalf("SearchEvents failed: %v", err)
		}
		// created + commented (from AddIssueComment)
		if len(events) < 1 {
			t.Errorf("expected at least 1 event for test-act-1, got %d", len(events))
		}
	})

	t.Run("SearchEvents_WithLimit", func(t *testing.T) {
		events, err := s.SearchEvents(ctx, types.EventFilter{Limit: 2})
		if err != nil {
			t.Fatalf("SearchEvents failed: %v", err)
		}
		if len(events) != 2 {
			t.Errorf("expected 2 events with limit, got %d", len(events))
		}
	})

	t.Run("SearchEvents_MultipleTypes", func(t *testing.T) {
		events, err := s.SearchEvents(ctx, types.EventFilter{
			EventTypes: []types.EventType{types.EventCreated, types.EventClosed},
		})
		if err != nil {
			t.Fatalf("SearchEvents failed: %v", err)
		}
		if len(events) < 4 {
			t.Errorf("expected at least 4 events (3 created + 1 closed), got %d", len(events))
		}
	})

	t.Run("AggregateByType", func(t *testing.T) {
		aggs, err := s.AggregateEventsByType(ctx, nil, nil)
		if err != nil {
			t.Fatalf("AggregateEventsByType failed: %v", err)
		}
		if len(aggs) == 0 {
			t.Fatal("expected aggregation results")
		}
		foundCreated := false
		for _, a := range aggs {
			if a.Key == "created" {
				foundCreated = true
				if a.Count != 3 {
					t.Errorf("expected 3 created events, got %d", a.Count)
				}
			}
		}
		if !foundCreated {
			t.Error("expected 'created' in aggregation")
		}
	})

	t.Run("AggregateByActor", func(t *testing.T) {
		aggs, err := s.AggregateEventsByActor(ctx, nil, nil)
		if err != nil {
			t.Fatalf("AggregateEventsByActor failed: %v", err)
		}
		if len(aggs) < 2 {
			t.Errorf("expected at least 2 actors (alice, bob), got %d", len(aggs))
		}
	})

	t.Run("AggregateByDay", func(t *testing.T) {
		aggs, err := s.AggregateEventsByDay(ctx, nil, nil)
		if err != nil {
			t.Fatalf("AggregateEventsByDay failed: %v", err)
		}
		if len(aggs) == 0 {
			t.Fatal("expected at least 1 day in aggregation")
		}
	})

	t.Run("EventDescription_Created", func(t *testing.T) {
		event := &types.Event{EventType: types.EventCreated}
		desc := eventDescription(event)
		if desc != "created" {
			t.Errorf("expected 'created', got %q", desc)
		}
	})

	t.Run("EventDescription_StatusChanged", func(t *testing.T) {
		old, new_ := "open", "in_progress"
		event := &types.Event{
			EventType: types.EventStatusChanged,
			OldValue:  &old,
			NewValue:  &new_,
		}
		desc := eventDescription(event)
		if desc != "open -> in_progress" {
			t.Errorf("expected 'open -> in_progress', got %q", desc)
		}
	})

	t.Run("EventDescription_Closed", func(t *testing.T) {
		reason := "done"
		event := &types.Event{
			EventType: types.EventClosed,
			NewValue:  &reason,
		}
		desc := eventDescription(event)
		if desc != "closed (done)" {
			t.Errorf("expected 'closed (done)', got %q", desc)
		}
	})

	t.Run("EventDescription_CommentTruncated", func(t *testing.T) {
		longText := "This is a very long comment that should definitely be truncated because it exceeds sixty characters limit"
		event := &types.Event{
			EventType: types.EventCommented,
			Comment:   &longText,
		}
		desc := eventDescription(event)
		if len(desc) > 80 {
			t.Errorf("expected truncated description, got %d chars: %q", len(desc), desc)
		}
	})
}
