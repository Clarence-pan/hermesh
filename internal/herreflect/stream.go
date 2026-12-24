package herreflect

import "encoding/json"

// StreamNote 是 her exec --output stream-json 里反思页要展示的一条。
type StreamNote struct {
	Kind       string
	Text       string
	ToolName   string
	ToolStatus string
	SessionID  string
	Report     string
}

// ParseStreamLine 读 her 的 Event JSONL。thinking/text 在 message_delta.delta 里。
func ParseStreamLine(line []byte) (StreamNote, bool) {
	var ev map[string]any
	if json.Unmarshal(line, &ev) != nil {
		return StreamNote{}, false
	}
	kind, _ := ev["type"].(string)
	switch kind {
	case "message_delta":
		delta, _ := ev["delta"].(map[string]any)
		dt, _ := delta["type"].(string)
		text, _ := delta["text"].(string)
		if text == "" {
			return StreamNote{}, false
		}
		if dt == "thinking" {
			return StreamNote{Kind: "thinking", Text: text}, true
		}
		if dt == "text" {
			return StreamNote{Kind: "text", Text: text}, true
		}
	case "thinking_delta", "thinking":
		return StreamNote{Kind: "thinking", Text: strAny(ev["text"], ev["delta"])}, true
	case "text_delta", "text":
		return StreamNote{Kind: "text", Text: strAny(ev["text"], ev["delta"])}, true
	case "tool_started":
		name := strAny(ev["name"], ev["title"])
		return StreamNote{Kind: "tool", ToolName: name, ToolStatus: "running", Text: name}, true
	case "tool_completed":
		name := strAny(ev["name"])
		if name == "" {
			if res, ok := ev["result"].(map[string]any); ok {
				name = strAny(res["tool_name"], res["name"])
			}
		}
		return StreamNote{Kind: "tool", ToolName: name, ToolStatus: "done", Text: name}, true
	case "approval_requested":
		name := strAny(ev["name"], ev["summary"])
		return StreamNote{Kind: "tool", ToolName: name, ToolStatus: "running", Text: "approval: " + name}, true
	case "session_started", "task_started":
		return StreamNote{Kind: "progress", SessionID: strAny(ev["session_id"]), Text: kind}, strAny(ev["session_id"]) != ""
	case "task_completed":
		return StreamNote{Kind: "progress", SessionID: strAny(ev["session_id"]), Report: strAny(ev["last_message"], ev["final_output"], ev["text"])}, true
	case "task_failed":
		return StreamNote{Kind: "error", Text: strAny(ev["error"], ev["text"])}, true
	}
	return StreamNote{}, false
}

func strAny(vals ...any) string {
	for _, v := range vals {
		switch t := v.(type) {
		case string:
			if t != "" {
				return t
			}
		case map[string]any:
			if s := strAny(t["message"], t["text"]); s != "" {
				return s
			}
		}
	}
	return ""
}
