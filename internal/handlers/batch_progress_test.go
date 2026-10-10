package handlers

import (
	"encoding/json"
	"testing"
)

// Both a starting batch and a paused batch have pending items but no active
// transfers. A refreshed UI needs the explicit execution flag to distinguish
// them and offer the correct action without relying on lost browser state.
func TestBatchProgressDistinguishesStartingAndPaused(t *testing.T) {
	for _, executing := range []bool{true, false} {
		handler := &BatchHandler{
			running: executing,
			tasks: []BatchTask{
				{ID: "next-video", Status: "pending"},
				{ID: "saved-video", Status: "done"},
			},
		}
		encoded, err := json.Marshal(handler.progressSnapshot())
		if err != nil {
			t.Fatal(err)
		}
		var wire struct {
			IsRunning *bool `json:"isRunning"`
			Running   int   `json:"running"`
			Total     int   `json:"total"`
			Done      int   `json:"done"`
			Tasks     []struct {
				Status string `json:"status"`
			} `json:"tasks"`
		}
		if err := json.Unmarshal(encoded, &wire); err != nil {
			t.Fatal(err)
		}
		if wire.IsRunning == nil || *wire.IsRunning != executing {
			t.Fatalf("execution state missing or incorrect: %s", encoded)
		}
		if wire.Running != 0 || wire.Total != 2 || wire.Done != 1 || wire.Tasks[0].Status != "pending" {
			t.Fatalf("legacy progress fields changed: %s", encoded)
		}
	}
}

func TestBatchProgressDoesNotCountPausedTransferAsRunning(t *testing.T) {
	handler := &BatchHandler{
		running: false,
		tasks:   []BatchTask{{ID: "video", Status: "downloading", Progress: 40}},
	}
	snapshot := handler.progressSnapshot()
	if snapshot["running"] != 0 || snapshot["isRunning"] != false {
		t.Fatalf("paused transfer reported as running: %#v", snapshot)
	}
	if _, exists := snapshot["currentTasks"]; exists {
		t.Fatal("paused transfers must not appear as active transfers")
	}
}
