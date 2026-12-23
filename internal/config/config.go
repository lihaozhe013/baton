package config

import (
	"time"

	"github.com/lihaozhe013/baton/internal/model"
)

const (
	AppName = "Baton"
	Version = "0.1.0"

	// AgentID is the only agent supported by this build. Multi-agent support is
	// intentionally deferred; the adapter below is hardcoded.
	AgentID             = "opencode"
	AgentName           = "OpenCode"
	AgentCommand        = "opencode"
	AgentProvider       = "opencode-go"
	AgentModelID        = "deepseek-v4.1-flash"
	AgentModelName      = "DeepSeek V4.1 Flash"
	AgentReasoning      = "max"
	AgentModel          = AgentProvider + "/" + AgentModelID + "#" + AgentReasoning
	AgentTimeoutMinutes = 30
	AgentTimeout        = AgentTimeoutMinutes * time.Minute
)

// DefaultAgent returns the hardcoded OpenCode adapter description exposed by
// the API. Users cannot customize the command, model, provider, or reasoning
// effort.
func DefaultAgent() model.Agent {
	return model.Agent{
		ID:             AgentID,
		Name:           AgentName,
		Command:        AgentCommand,
		Args:           []string{"run", "--auto", "--model", AgentModel, "{{prompt}}"},
		Model:          AgentModel,
		ModelName:      AgentModelName,
		Provider:       AgentProvider,
		Reasoning:      AgentReasoning,
		TimeoutMinutes: AgentTimeoutMinutes,
		Builtin:        true,
	}
}

// AgentArgs returns the exact non-interactive command arguments used for every
// run. The provider, model, reasoning effort, and auto-approval flag are fixed.
func AgentArgs(prompt string) []string {
	return []string{"run", "--auto", "--model", AgentModel, prompt}
}
