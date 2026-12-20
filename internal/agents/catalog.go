// Package agents defines the bundled ACP agent catalog reverse-engineered
// from Toad's data/agents/*.toml manifests.
package agents

import (
	"os/exec"
	"strings"
)

// Agent describes an external coding or chat agent speaking ACP over stdio.
type Agent struct {
	Identity    string
	Name        string
	ShortName   string
	Type        string // "coding", "chat", "assistant"
	Description string
	Command     string
	InstallHint string
	Recommended bool
}

// Available reports whether the agent's launcher binary is on PATH.
func (a Agent) Available() bool {
	fields := strings.Fields(a.Command)
	if len(fields) == 0 {
		return false
	}
	_, err := exec.LookPath(fields[0])
	return err == nil
}

// Catalog returns all 22 bundled ACP agents.
func Catalog() []Agent {
	return []Agent{
		{
			Identity:    "antigravity.google",
			Name:        "Antigravity",
			ShortName:   "agy",
			Type:        "coding",
			Description: "Google Antigravity coding agent with native ACP stdio support.",
			Command:     "agy acp",
			InstallHint: "Install Antigravity CLI (https://antigravity.google)",
			Recommended: true,
		},
		{
			Identity:    "claude.com",
			Name:        "Claude Code",
			ShortName:   "claude",
			Type:        "coding",
			Description: "Unleash Claude's raw power directly in your terminal.",
			Command:     "claude-agent-acp",
			InstallHint: "npm install -g @agentclientprotocol/claude-agent-acp",
			Recommended: true,
		},
		{
			Identity:    "openai.com",
			Name:        "Codex CLI",
			ShortName:   "codex",
			Type:        "coding",
			Description: "Lightweight coding agent by OpenAI with native ACP support.",
			Command:     "npx @zed-industries/codex-acp",
			InstallHint: "npm install -g @zed-industries/codex-acp",
			Recommended: true,
		},
		{
			Identity:    "geminicli.com",
			Name:        "Gemini CLI",
			ShortName:   "gemini",
			Type:        "coding",
			Description: "Query and edit large codebases from your terminal.",
			Command:     "gemini --experimental-acp",
			InstallHint: "npm install -g @google/gemini-cli",
			Recommended: true,
		},
		{
			Identity:    "opencode.ai",
			Name:        "OpenCode",
			ShortName:   "opencode",
			Type:        "coding",
			Description: "Open-source terminal coding agent with ACP support.",
			Command:     "opencode acp",
			InstallHint: "npm i -g opencode-ai",
			Recommended: true,
		},
		{
			Identity:    "ampcode.com",
			Name:        "Amp (AmpCode)",
			ShortName:   "amp",
			Type:        "coding",
			Description: "Open-source ACP adapter exposing the Amp CLI.",
			Command:     "npx -y amp-acp",
			InstallHint: "npm install -g amp-acp",
		},
		{
			Identity:    "augmentcode.com",
			Name:        "Auggie (Augment Code)",
			ShortName:   "auggie",
			Type:        "coding",
			Description: "Augment Code terminal agent with ACP support.",
			Command:     "auggie --acp",
			InstallHint: "npm install -g @augmentcode/auggie",
		},
		{
			Identity:    "copilot.github.com",
			Name:        "Copilot",
			ShortName:   "copilot",
			Type:        "coding",
			Description: "GitHub Copilot in your terminal.",
			Command:     "copilot --acp",
			InstallHint: "npm install -g @github/copilot",
		},
		{
			Identity:    "crowai.dev",
			Name:        "crow-cli",
			ShortName:   "crow-cli",
			Type:        "coding",
			Description: "Minimal ACP-native coding agent reference implementation.",
			Command:     "crow-cli acp",
			InstallHint: "uv tool install crow-cli",
		},
		{
			Identity:    "cursor.com",
			Name:        "Cursor",
			ShortName:   "cursor",
			Type:        "coding",
			Description: "Cursor AI coding assistant with native ACP support.",
			Command:     "agent acp",
			InstallHint: "curl https://cursor.com/install -fsS | bash",
		},
		{
			Identity:    "deepagents.langchain.com",
			Name:        "Deep Agents",
			ShortName:   "deepagents",
			Type:        "coding",
			Description: "LangChain's open-source terminal coding agent on LangGraph.",
			Command:     "deepagents-code --acp",
			InstallHint: "pip install deepagents-code",
		},
		{
			Identity:    "docker.com",
			Name:        "Docker cagent",
			ShortName:   "cagent",
			Type:        "coding",
			Description: "Docker Engineering's agent builder and runtime with ACP.",
			Command:     "cagent acp",
			InstallHint: "Install Docker Desktop with cagent",
		},
		{
			Identity:    "goose.ai",
			Name:        "Goose",
			ShortName:   "goose",
			Type:        "coding",
			Description: "Extensible open-source AI agent for any LLM.",
			Command:     "goose acp",
			InstallHint: "brew install block-goose-cli",
		},
		{
			Identity:    "grok.x.ai",
			Name:        "Grok Build",
			ShortName:   "grok",
			Type:        "coding",
			Description: "Grok Build coding agent for the terminal.",
			Command:     "grok agent stdio",
			InstallHint: "Install Grok Build CLI",
		},
		{
			Identity:    "inference.huggingface.co",
			Name:        "Hugging Face Inference",
			ShortName:   "hf",
			Type:        "chat",
			Description: "Chat via Hugging Face Inference Providers over ACP.",
			Command:     "hf-inference-acp -x",
			InstallHint: "uv tool install hf-inference-acp",
		},
		{
			Identity:    "kimi.com",
			Name:        "Kimi CLI",
			ShortName:   "kimi",
			Type:        "coding",
			Description: "Kimi CLI coding and terminal operations agent.",
			Command:     "kimi acp",
			InstallHint: "uv tool install kimi-cli",
		},
		{
			Identity:    "kiro.dev",
			Name:        "Kiro CLI",
			ShortName:   "kiro",
			Type:        "coding",
			Description: "AWS AI-assisted development agent with native ACP support.",
			Command:     "kiro-cli acp",
			InstallHint: "Install Kiro CLI",
		},
		{
			Identity:    "openclaw.ai",
			Name:        "OpenClaw",
			ShortName:   "openclaw",
			Type:        "assistant",
			Description: "Experimental general-purpose assistant over ACP.",
			Command:     "openclaw acp",
			InstallHint: "Install OpenClaw CLI",
		},
		{
			Identity:    "openhands.dev",
			Name:        "OpenHands",
			ShortName:   "openhands",
			Type:        "coding",
			Description: "Open platform for coding agents.",
			Command:     "openhands acp",
			InstallHint: "uv tool install openhands-ai",
		},
		{
			Identity:    "stakpak.dev",
			Name:        "Stakpak Agent",
			ShortName:   "stakpak",
			Type:        "coding",
			Description: "Terminal-native DevOps agent in Rust with ACP support.",
			Command:     "stakpak acp",
			InstallHint: "cargo install stakpak",
		},
		{
			Identity:    "vibe.mistral.ai",
			Name:        "Mistral Vibe",
			ShortName:   "vibe",
			Type:        "coding",
			Description: "Open-source agentic coding CLI from Mistral.",
			Command:     "vibe-acp",
			InstallHint: "uv tool install mistral-vibe",
		},
		{
			Identity:    "vtcode.dev",
			Name:        "VT Code",
			ShortName:   "vtcode",
			Type:        "coding",
			Description: "Rust coding agent with Tree-sitter, ast-grep, and ACP.",
			Command:     "vtcode acp",
			InstallHint: "cargo install vtcode",
		},
	}
}

// Find locates a bundled agent by short name, identity, or case-insensitive name.
func Find(query string) (Agent, bool) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return Agent{}, false
	}
	for _, a := range Catalog() {
		if strings.ToLower(a.ShortName) == q ||
			strings.ToLower(a.Identity) == q ||
			strings.ToLower(a.Name) == q {
			return a, true
		}
	}
	return Agent{}, false
}

// Custom builds a synthetic Agent descriptor for an arbitrary ACP command.
func Custom(command string) Agent {
	fields := strings.Fields(command)
	label := command
	if len(fields) > 0 {
		label = fields[0]
	}
	return Agent{
		Identity:    label + ".custom.coffin",
		Name:        label,
		ShortName:   label,
		Type:        "coding",
		Description: "Custom ACP command: " + command,
		Command:     command,
	}
}
