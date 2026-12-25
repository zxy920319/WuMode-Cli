package main

// Only these identifiers can cross the hook boundary. No tool inputs, outputs,
// environment, working directory, prompt or assistant message are retained.
type codexActivity struct {
	Event   string `json:"hook_event_name"`
	Session string `json:"session_id"`
	Turn    string `json:"turn_id"`
	Tool    string `json:"tool_use_id"`
	Agent   string `json:"agent_id"`
}
