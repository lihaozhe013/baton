package scheduler

import (
	"strings"
	"testing"
	"time"

	"github.com/lihaozhe013/baton/internal/model"
)

func TestAssemblePrompt(t *testing.T) {
	t0 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	task := model.Task{
		ID:          "TASK-7",
		Title:       "Add login throttling",
		Description: "Limit failed login attempts per IP.",
	}
	messages := []model.TaskMessage{
		{
			Role:      model.RoleAgent,
			AgentID:   "opencode",
			Content:   "Implemented the limiter and added tests.",
			CreatedAt: t0,
		},
		{
			Role:      model.RoleUser,
			Content:   "Also add a metrics counter.",
			CreatedAt: t0.Add(time.Hour),
		},
	}

	prompt := AssemblePrompt(task, messages, "/tmp/project")
	checks := []string{
		"# Baton task TASK-7",
		"**Title:** Add login throttling",
		"Limit failed login attempts per IP.",
		"Agent report (opencode) - 2026-12-23 10:00 UTC",
		"Implemented the limiter and added tests.",
		"User message - 2026-12-23 11:00 UTC",
		"Also add a metrics counter.",
		"Work directly in the existing working tree at `/tmp/project`",
		"Do not wait for user input or confirmation.",
		"concise Markdown report",
	}
	for _, want := range checks {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q:\n%s", want, prompt)
		}
	}
	if strings.Index(prompt, "Implemented the limiter") > strings.Index(prompt, "Also add a metrics counter") {
		t.Fatal("history messages are not in chronological order")
	}

	empty := AssemblePrompt(model.Task{ID: "TASK-8", Title: "Empty"}, nil, "/tmp/project")
	if !strings.Contains(empty, "(no additional description provided)") {
		t.Fatalf("empty description placeholder missing:\n%s", empty)
	}
	if !strings.Contains(empty, "No follow-up messages or prior execution reports yet.") {
		t.Fatalf("empty history placeholder missing:\n%s", empty)
	}
}
