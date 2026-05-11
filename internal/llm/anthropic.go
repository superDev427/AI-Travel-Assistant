package llm

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"
)

// AnthropicClient is the real LLM client backed by Anthropic's Go SDK.
//
// Two things make this implementation slightly non-trivial:
//
//  1. Conversation history is stored as our own ContentBlock structs (so we
//     can replay it across SSE turns and read it from SQLite). On each call
//     we rebuild it into the SDK's typed MessageParam tree.
//
//  2. The SDK streams over a typed event union. Text deltas can be forwarded
//     immediately, but tool_use blocks only have a complete `input` once the
//     stream has been fully accumulated — so we flush tool_use events at the
//     end, after walking the accumulated message.
//
// System prompt + tool definitions are sent with cache_control=ephemeral so
// the second turn onwards reads them from Anthropic's prompt cache.
type AnthropicClient struct {
	api   anthropic.Client
	model string
}

// NewAnthropicClient builds the SDK client. If apiKey is empty the SDK falls
// back to the ANTHROPIC_API_KEY env var.
func NewAnthropicClient(apiKey, model string) *AnthropicClient {
	var opts []option.RequestOption
	if apiKey != "" {
		opts = append(opts, option.WithAPIKey(apiKey))
	}
	return &AnthropicClient{
		api:   anthropic.NewClient(opts...),
		model: model,
	}
}

func (c *AnthropicClient) StreamChat(ctx context.Context, req ChatRequest) (<-chan Event, error) {
	params, err := c.buildParams(req)
	if err != nil {
		return nil, err
	}

	out := make(chan Event, 32)
	go func() {
		defer close(out)

		stream := c.api.Messages.NewStreaming(ctx, params)
		message := anthropic.Message{}

		for stream.Next() {
			ev := stream.Current()
			if err := message.Accumulate(ev); err != nil {
				out <- Event{Type: EventError, Err: fmt.Errorf("accumulate: %w", err)}
				return
			}
			// Forward text deltas as they arrive so the UI sees streaming.
			switch v := ev.AsAny().(type) {
			case anthropic.ContentBlockDeltaEvent:
				if td, ok := v.Delta.AsAny().(anthropic.TextDelta); ok {
					select {
					case <-ctx.Done():
						out <- Event{Type: EventError, Err: ctx.Err()}
						return
					case out <- Event{Type: EventTextDelta, TextDelta: td.Text}:
					}
				}
			}
		}
		if err := stream.Err(); err != nil {
			out <- Event{Type: EventError, Err: err}
			return
		}

		// Stream finished cleanly. Emit one tool_use event per tool_use block
		// in the accumulated message; the agent loop will execute each tool
		// and call StreamChat again with the results.
		for _, block := range message.Content {
			if tu, ok := block.AsAny().(anthropic.ToolUseBlock); ok {
				raw := []byte(tu.JSON.Input.Raw())
				if len(raw) == 0 {
					raw = []byte("{}")
				}
				out <- Event{
					Type:      EventToolUse,
					ToolUseID: tu.ID,
					ToolName:  tu.Name,
					ToolInput: json.RawMessage(raw),
				}
			}
		}
		out <- Event{Type: EventStop, StopReason: string(message.StopReason)}
	}()
	return out, nil
}

func (c *AnthropicClient) buildParams(req ChatRequest) (anthropic.MessageNewParams, error) {
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 4096
	}

	// System prompt — caches the static portion so follow-up turns are cheap.
	system := []anthropic.TextBlockParam{{
		Text:         req.System,
		CacheControl: anthropic.NewCacheControlEphemeralParam(),
	}}

	// Tool definitions.
	tools := make([]anthropic.ToolUnionParam, 0, len(req.Tools))
	for _, t := range req.Tools {
		schema := anthropic.ToolInputSchemaParam{}
		if props, ok := t.InputSchema["properties"].(map[string]any); ok {
			schema.Properties = props
		}
		if reqList, ok := t.InputSchema["required"].([]string); ok && len(reqList) > 0 {
			schema.Required = reqList
		}
		tools = append(tools, anthropic.ToolUnionParam{OfTool: &anthropic.ToolParam{
			Name:        t.Name,
			Description: anthropic.String(t.Description),
			InputSchema: schema,
		}})
	}

	// Messages — convert our ContentBlocks into the SDK's typed union.
	messages := make([]anthropic.MessageParam, 0, len(req.Messages))
	for _, m := range req.Messages {
		blocks, err := toContentBlockParams(m.Content)
		if err != nil {
			return anthropic.MessageNewParams{}, err
		}
		switch m.Role {
		case RoleUser:
			messages = append(messages, anthropic.NewUserMessage(blocks...))
		case RoleAssistant:
			messages = append(messages, anthropic.NewAssistantMessage(blocks...))
		default:
			return anthropic.MessageNewParams{}, fmt.Errorf("unknown role %q", m.Role)
		}
	}

	return anthropic.MessageNewParams{
		Model:     anthropic.Model(c.model),
		MaxTokens: int64(maxTokens),
		System:    system,
		Tools:     tools,
		Messages:  messages,
	}, nil
}

func toContentBlockParams(blocks []ContentBlock) ([]anthropic.ContentBlockParamUnion, error) {
	out := make([]anthropic.ContentBlockParamUnion, 0, len(blocks))
	for _, b := range blocks {
		switch b.Type {
		case BlockText:
			out = append(out, anthropic.NewTextBlock(b.Text))
		case BlockToolUse:
			out = append(out, anthropic.ContentBlockParamUnion{
				OfToolUse: &anthropic.ToolUseBlockParam{
					ID:    b.ToolUseID,
					Name:  b.ToolName,
					Input: b.ToolInput,
				},
			})
		case BlockToolResult:
			out = append(out, anthropic.NewToolResultBlock(
				b.ToolResultID,
				b.ToolResultContent,
				b.ToolResultIsError,
			))
		default:
			return nil, fmt.Errorf("unknown block type %q", b.Type)
		}
	}
	return out, nil
}
