package capture

import "testing"

func TestParseReadsVLLMReasoningField(t *testing.T) {
	stream := "data: {\"choices\":[{\"delta\":{\"reasoning\":\"The check\"}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"reasoning\":\" passes\"}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"content\":\"Done\"},\"finish_reason\":\"stop\"}]}\n\n" +
		"data: [DONE]\n\n"
	p := Parse([]byte(stream), "text/event-stream")
	if p.Reasoning != "The check passes" || p.Content != "Done" {
		t.Fatalf("got reasoning %q, content %q", p.Reasoning, p.Content)
	}

	whole := `{"choices":[{"message":{"content":"Done","reasoning":"Thought"},"finish_reason":"stop"}]}`
	if p := Parse([]byte(whole), "application/json"); p.Reasoning != "Thought" {
		t.Fatalf("got reasoning %q", p.Reasoning)
	}

	_, _, r, _ := chunk([]byte(`{"choices":[{"delta":{"reasoning":"live"}}]}`))
	if r != "live" {
		t.Fatalf("chunk reasoning %q", r)
	}
}

func TestToolCallSnapshotKeepsItsArguments(t *testing.T) {
	var ps parser
	add := func(data string) {
		x, _, _, _ := chunk([]byte(data))
		ps.add(x)
	}
	add(`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"write","arguments":"{\"pa"}}]}}]}`)
	before := ps.result()
	add(`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"th\":1}"}}]}}]}`)
	if got := before.ToolCalls[0].Arguments; got != `{"pa` {
		t.Errorf("earlier snapshot changed to %q", got)
	}
	if got := ps.result().ToolCalls[0]; got.Name != "write" || got.ID != "a" || got.Arguments != `{"path":1}` {
		t.Errorf("tool call %+v", got)
	}
}
