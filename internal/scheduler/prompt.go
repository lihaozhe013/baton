package scheduler

import (
	"fmt"
	"strings"
	"time"

	"github.com/lihaozhe013/baton/internal/config"
	"github.com/lihaozhe013/baton/internal/model"
)

// AssemblePrompt builds the complete fresh-session prompt for a task. It
// includes the original request, the full conversation and execution history,
// and explicit non-interactive working rules.
func AssemblePrompt(task model.Task, messages []model.TaskMessage, repoPath string) string {
	var b strings.Builder
	b.WriteString("# Baton task ")
	b.WriteString(task.ID)
	b.WriteString("\n\n")
	b.WriteString("You are an autonomous coding agent working inside the current Git repository. ")
	b.WriteString("Complete the task below by making the required changes directly in the repository. ")
	b.WriteString("Do not ask the user questions; make reasonable decisions and finish the work.\n\n")

	b.WriteString("## Original request\n\n")
	b.WriteString("**Title:** ")
	b.WriteString(task.Title)
	b.WriteString("\n\n**Description:**\n\n")
	desc := strings.TrimSpace(task.Description)
	if desc == "" {
		desc = "(no additional description provided)"
	}
	b.WriteString(desc)
	b.WriteString("\n\n## Conversation and execution history\n\n")

	if len(messages) == 0 {
		b.WriteString("No follow-up messages or prior execution reports yet.\n")
	} else {
		for _, msg := range messages {
			b.WriteString("### ")
			b.WriteString(messageHeading(msg))
			b.WriteString(" - ")
			b.WriteString(formatPromptTime(msg.CreatedAt))
			b.WriteString("\n\n")
			content := strings.TrimSpace(msg.Content)
			if content == "" {
				content = "(empty message)"
			}
			b.WriteString(content)
			b.WriteString("\n\n")
		}
	}

	b.WriteString("## Working rules\n\n")
	b.WriteString("- Work directly in the existing working tree at `")
	b.WriteString(repoPath)
	b.WriteString("`; do not create a new worktree or branch unless the task explicitly asks for it.\n")
	b.WriteString("- Treat the most recent user follow-up as the current priority while preserving earlier requirements that are still relevant.\n")
	b.WriteString("- Do not wait for user input or confirmation. You are running unattended with automatic approval.\n")
	b.WriteString("- Use the tools available to you to edit files and verify your work with relevant tests or checks.\n")
	b.WriteString("- When finished, reply with a concise Markdown report that lists the files changed, the verification performed, and any remaining issues.\n")
	return b.String()
}

func messageHeading(msg model.TaskMessage) string {
	switch msg.Role {
	case model.RoleUser:
		return "User message"
	case model.RoleAgent:
		agentID := msg.AgentID
		if agentID == "" {
			agentID = config.AgentID
		}
		return fmt.Sprintf("Agent report (%s)", agentID)
	case model.RoleSystem:
		return "System note"
	default:
		return "Message"
	}
}

func formatPromptTime(t time.Time) string {
	if t.IsZero() {
		return "unknown time"
	}
	return t.UTC().Format("2006-01-02 15:04 UTC")
}
