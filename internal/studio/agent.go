package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"mc-server-panel/internal/events"
	"mc-server-panel/internal/llm"
	"mc-server-panel/internal/models"
	"mc-server-panel/internal/store"
)

// LLMSettingsKey is the settings-table key holding the llm.Config JSON.
const LLMSettingsKey = "studio.llm"

const maxAgentSteps = 40

// Agent runs the Mod Studio chat loop: one active run per mod, streaming
// events onto the bus (type "studio", data keyed by modId).
type Agent struct {
	Store   *store.Store
	Bus     *events.Bus
	WS      *Workspace
	Builder *Builder
	// OnBuild is called after every successful build (jar distribution to
	// linked servers lives at the API layer).
	OnBuild func(ctx context.Context, mod *models.StudioMod, jarPath string)

	mu   sync.Mutex
	runs map[string]context.CancelFunc
}

func NewAgent(st *store.Store, bus *events.Bus, ws *Workspace, b *Builder) *Agent {
	return &Agent{Store: st, Bus: bus, WS: ws, Builder: b, runs: map[string]context.CancelFunc{}}
}

func (a *Agent) publish(modID string, data map[string]any) {
	data["modId"] = modID
	a.Bus.Publish("studio", data)
}

// Running reports whether an agent run is active for the mod.
func (a *Agent) Running(modID string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.runs[modID]
	return ok
}

// Stop cancels the mod's active run, if any.
func (a *Agent) Stop(modID string) {
	a.mu.Lock()
	cancel := a.runs[modID]
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Config loads the LLM configuration from settings.
func (a *Agent) Config(ctx context.Context) (llm.Config, error) {
	var cfg llm.Config
	raw, err := a.Store.GetSetting(ctx, LLMSettingsKey)
	if err != nil || raw == "" {
		return cfg, err
	}
	return cfg, json.Unmarshal([]byte(raw), &cfg)
}

// Send persists the user message and starts an agent run in the background.
func (a *Agent) Send(ctx context.Context, mod *models.StudioMod, text, model string) error {
	cfg, err := a.Config(ctx)
	if err != nil {
		return err
	}
	prov, mdl, ok := cfg.FindModel(model)
	if !ok {
		return errors.New("no LLM model configured — add a provider in Settings → Mod Studio LLM")
	}

	a.mu.Lock()
	if _, busy := a.runs[mod.ID]; busy {
		a.mu.Unlock()
		return errors.New("agent is already running for this mod")
	}
	runCtx, cancel := context.WithCancel(context.Background())
	a.runs[mod.ID] = cancel
	a.mu.Unlock()

	msg := &models.StudioMessage{ModID: mod.ID, Role: "user",
		Blocks: []models.ChatBlock{{Type: "text", Text: text}}}
	if err := a.Store.AddStudioMessage(ctx, msg); err != nil {
		a.clearRun(mod.ID)
		return err
	}
	a.publish(mod.ID, map[string]any{"kind": "message", "message": msg})

	go a.run(runCtx, mod, prov, mdl)
	return nil
}

func (a *Agent) clearRun(modID string) {
	a.mu.Lock()
	if cancel, ok := a.runs[modID]; ok {
		delete(a.runs, modID)
		cancel()
	}
	a.mu.Unlock()
}

// run is the tool-use loop.
func (a *Agent) run(ctx context.Context, mod *models.StudioMod, prov llm.Provider, model string) {
	defer func() {
		a.clearRun(mod.ID)
		a.publish(mod.ID, map[string]any{"kind": "done"})
	}()
	a.publish(mod.ID, map[string]any{"kind": "status", "running": true})

	for step := 0; step < maxAgentSteps; step++ {
		history, err := a.Store.ListStudioMessages(ctx, mod.ID)
		if err != nil {
			a.fail(mod.ID, err)
			return
		}
		msgs := toLLMMessages(systemPrompt(mod, a.WS.Tree(mod.ID)), history)

		res, err := llm.Stream(ctx, prov, llm.Request{
			Model:     model,
			Messages:  msgs,
			Tools:     toolDefs(),
			MaxTokens: 8192,
		}, func(ev llm.Event) {
			switch ev.Type {
			case "text":
				a.publish(mod.ID, map[string]any{"kind": "delta", "block": "text", "text": ev.Text})
			case "reasoning":
				a.publish(mod.ID, map[string]any{"kind": "delta", "block": "reasoning", "text": ev.Text})
			case "tool_call":
				a.publish(mod.ID, map[string]any{"kind": "toolStart",
					"id": ev.Call.ID, "name": ev.Call.Name, "args": llm.Truncate(ev.Call.Args, 2048)})
			}
		})
		if err != nil {
			if ctx.Err() != nil {
				a.publish(mod.ID, map[string]any{"kind": "stopped"})
				return
			}
			a.fail(mod.ID, err)
			return
		}

		// Persist the assistant turn.
		var blocks []models.ChatBlock
		if res.Reasoning != "" {
			blocks = append(blocks, models.ChatBlock{Type: "reasoning", Text: res.Reasoning})
		}
		if res.Text != "" {
			blocks = append(blocks, models.ChatBlock{Type: "text", Text: res.Text})
		}
		for _, tc := range res.ToolCalls {
			blocks = append(blocks, models.ChatBlock{Type: "tool_call", ID: tc.ID, Name: tc.Name, Args: tc.Args})
		}
		if len(blocks) > 0 {
			am := &models.StudioMessage{ModID: mod.ID, Role: "assistant", Blocks: blocks}
			if err := a.Store.AddStudioMessage(context.Background(), am); err != nil {
				a.fail(mod.ID, err)
				return
			}
			a.publish(mod.ID, map[string]any{"kind": "message", "message": am,
				"tokens": map[string]int{"in": res.InputTokens, "out": res.OutputTokens}})
		}

		if len(res.ToolCalls) == 0 {
			return // final answer produced
		}

		for _, tc := range res.ToolCalls {
			if ctx.Err() != nil {
				a.publish(mod.ID, map[string]any{"kind": "stopped"})
				return
			}
			result := a.execTool(ctx, mod, tc)
			tm := &models.StudioMessage{ModID: mod.ID, Role: "tool",
				Blocks: []models.ChatBlock{{Type: "tool_result", ID: tc.ID, Name: tc.Name, Text: result}}}
			if err := a.Store.AddStudioMessage(context.Background(), tm); err != nil {
				a.fail(mod.ID, err)
				return
			}
			a.publish(mod.ID, map[string]any{"kind": "message", "message": tm})
		}
	}
	a.fail(mod.ID, fmt.Errorf("agent stopped after %d steps without a final answer; send a follow-up to continue", maxAgentSteps))
}

func (a *Agent) fail(modID string, err error) {
	a.publish(modID, map[string]any{"kind": "error", "error": err.Error()})
}

// Clear wipes the chat history (the workspace is untouched).
func (a *Agent) Clear(ctx context.Context, modID string) error {
	if a.Running(modID) {
		return errors.New("stop the running agent first")
	}
	return a.Store.ClearStudioMessages(ctx, modID)
}

// Compact replaces the chat history with an LLM-produced summary.
func (a *Agent) Compact(ctx context.Context, mod *models.StudioMod, model string) error {
	if a.Running(mod.ID) {
		return errors.New("stop the running agent first")
	}
	cfg, err := a.Config(ctx)
	if err != nil {
		return err
	}
	prov, mdl, ok := cfg.FindModel(model)
	if !ok {
		return errors.New("no LLM model configured")
	}
	history, err := a.Store.ListStudioMessages(ctx, mod.ID)
	if err != nil {
		return err
	}
	if len(history) == 0 {
		return nil
	}

	transcript := renderTranscript(history)
	res, err := llm.Stream(ctx, prov, llm.Request{
		Model: mdl,
		Messages: []llm.Message{
			{Role: "system", Content: "You compact a mod-development chat. Produce a dense summary that lets the work continue seamlessly: the user's goals and decisions, what has been implemented (files, APIs used), current build state, open issues and next steps. Answer with the summary only."},
			{Role: "user", Content: llm.Truncate(transcript, 200*1024)},
		},
		MaxTokens: 4096,
	}, func(llm.Event) {})
	if err != nil {
		return err
	}
	summary := strings.TrimSpace(res.Text)
	if summary == "" {
		return errors.New("model returned an empty summary")
	}
	if err := a.Store.ClearStudioMessages(ctx, mod.ID); err != nil {
		return err
	}
	sm := &models.StudioMessage{ModID: mod.ID, Role: "summary",
		Blocks: []models.ChatBlock{{Type: "summary", Text: summary}}}
	if err := a.Store.AddStudioMessage(ctx, sm); err != nil {
		return err
	}
	a.publish(mod.ID, map[string]any{"kind": "history"})
	return nil
}

// toLLMMessages converts stored history to the provider-neutral wire format.
func toLLMMessages(system string, history []models.StudioMessage) []llm.Message {
	out := []llm.Message{{Role: "system", Content: system}}
	for _, m := range history {
		switch m.Role {
		case "user":
			out = append(out, llm.Message{Role: "user", Content: joinText(m.Blocks)})
		case "summary":
			out = append(out, llm.Message{Role: "user",
				Content: "[Summary of the earlier conversation]\n" + joinText(m.Blocks)})
		case "assistant":
			msg := llm.Message{Role: "assistant", Content: joinText(m.Blocks)}
			for _, b := range m.Blocks {
				if b.Type == "tool_call" {
					msg.ToolCalls = append(msg.ToolCalls, llm.ToolCall{ID: b.ID, Name: b.Name, Args: b.Args})
				}
			}
			out = append(out, msg)
		case "tool":
			for _, b := range m.Blocks {
				if b.Type == "tool_result" {
					out = append(out, llm.Message{Role: "tool", Content: b.Text, ToolCallID: b.ID})
				}
			}
		}
	}
	return out
}

// joinText concatenates text-bearing blocks (reasoning excluded — it is never
// sent back to the model).
func joinText(blocks []models.ChatBlock) string {
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" || b.Type == "summary" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n")
}

// renderTranscript flattens history into plain text for compaction.
func renderTranscript(history []models.StudioMessage) string {
	var b strings.Builder
	for _, m := range history {
		for _, blk := range m.Blocks {
			switch blk.Type {
			case "text", "summary":
				fmt.Fprintf(&b, "[%s] %s\n", m.Role, blk.Text)
			case "tool_call":
				fmt.Fprintf(&b, "[tool call] %s(%s)\n", blk.Name, llm.Truncate(blk.Args, 500))
			case "tool_result":
				fmt.Fprintf(&b, "[tool result %s] %s\n", blk.Name, llm.Truncate(blk.Text, 800))
			}
		}
	}
	return b.String()
}

// ContextTokens estimates the prompt size of the stored history.
func (a *Agent) ContextTokens(mod *models.StudioMod, history []models.StudioMessage) int {
	return llm.EstimateTokens(toLLMMessages(systemPrompt(mod, a.WS.Tree(mod.ID)), history))
}
