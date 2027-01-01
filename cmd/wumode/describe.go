package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

type schemaFields map[string]any

func objectSchema(props schemaFields, required ...string) schemaFields {
	s := schemaFields{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func describeOperation(args []string, out io.Writer) error {
	if len(args) < 1 || len(args) > 2 || len(args) == 2 && args[1] != "--schema" {
		return fmt.Errorf("usage: describe OPERATION [--schema]")
	}
	op := args[0]
	if strings.HasPrefix(op, "business:") {
		op = strings.TrimPrefix(op, "business:")
	}
	d := schemaFields{"source": "local", "authorization": "Check current capabilities and target before use. Local examples grant no access."}
	emit := func() error { return json.NewEncoder(out).Encode(d) }
	switch op {
	case "context-facts", "board.context-facts", "board.resume-check", "resume-check":
		d["status"] = "internal"
		d["next"] = "Use compile-context or the ticket workflow."
		return emit()
	case "assistant.take", "assistant.result", "assistant/v1/take", "assistant/v1/result":
		d["status"] = "device_lease"
		d["next"] = "Only the live Assistant instance can use this protocol."
		return emit()
	}
	var schema schemaFields
	var example any = schemaFields{}
	uuidField := schemaFields{"type": "string", "format": "uuid", "not": schemaFields{"const": "00000000-0000-0000-0000-000000000000"}}
	key := schemaFields{"type": "string", "pattern": ticketKeyPattern.String()}
	cmd := strings.TrimPrefix(op, "board.")
	permission := "board." + cmd
	effect, retry, readback := "read", "Retry only after checking identity and current access.", "Compare project and current version before acting."
	switch op {
	case "overview", "board.overview":
		schema = objectSchema(schemaFields{})
	case "context", "board.context":
		schema = objectSchema(schemaFields{"ticket_key": key, "ticket_id": uuidField})
		schema["oneOf"] = []schemaFields{{"required": []string{"ticket_key"}}, {"required": []string{"ticket_id"}}}
		example = schemaFields{"ticket_key": "DEMO-17"}
	case "board.stream":
		cmd = "business board.stream"
		permission = op
		schema = objectSchema(schemaFields{"input": objectSchema(schemaFields{})})
		readback = "Compare row_version per ticket. No filters."
	case "ticket.create":
		cmd = "manage"
		permission = "board.task"
		effect = "write: create a ticket only when requested. Generate fresh object_id and request_id for each new ticket."
		retry = "On uncertain delivery reconcile by object_id, then reuse the identical request and request_id."
		readback = "Read context by the returned ticket_id. Check title and state."
		task := objectSchema(schemaFields{
			"Title": schemaFields{"type": "string", "minLength": 1, "pattern": `\S`},
			"Tags":  schemaFields{"type": "array", "items": schemaFields{"type": "string"}},
		}, "Title", "Tags")
		schema = objectSchema(schemaFields{
			"kind":      schemaFields{"const": "task"},
			"object_id": uuidField, "request_id": uuidField,
			"row_version": schemaFields{"const": 0}, "task": task,
		}, "kind", "object_id", "request_id", "row_version", "task")
		example = schemaFields{"kind": "task", "object_id": "31916f43-f4b4-412f-a74b-9000bf7a623e", "request_id": "64d540ad-5642-4338-b70b-33e9b5138400", "row_version": 0, "task": schemaFields{"Title": "Example", "Tags": []string{}}}
	case "compile-context":
		permission = "board.context"
		readback = "Check status, missing, conflicts and restrictions. Delta requires a saved full view still present in this session."
		example = schemaFields{"ticket_key": "DEMO-17", "mode": "preview"}
		enum := func(values ...string) schemaFields { return schemaFields{"enum": values} }
		topic := schemaFields{
			"type": "string", "minLength": 1, "maxLength": 64,
			"pattern": `^[\p{L}\p{M}\p{Nd} _+#-]+$`,
			"not":     schemaFields{"pattern": `^ +$`},
		}
		schema = objectSchema(schemaFields{
			"ticket_key": key, "ticket_id": uuidField,
			"ticket_keys": schemaFields{"type": "array", "minItems": 1, "maxItems": 16, "uniqueItems": true, "items": key},
			"mode":        enum("pointer", "preview", "full", "delta"),
			"purpose":     enum("handoff", "review", "resume", "recovery", "work"),
			"audience":    enum("self"), "format": enum("markdown", "json"),
			"memory":         enum("off", "optional", "required"),
			"include_shared": schemaFields{"type": "boolean"},
			"budget_units":   schemaFields{"type": "integer", "minimum": 512, "maximum": 128000},
			"topics":         schemaFields{"type": "array", "maxItems": 4, "items": topic},
			"baseline_id":    uuidField, "context_present": schemaFields{"const": true},
		})
		schema["oneOf"] = []schemaFields{{"required": []string{"ticket_key"}}, {"required": []string{"ticket_id"}}, {"required": []string{"ticket_keys"}}}
		schema["dependentSchemas"] = schemaFields{"ticket_keys": schemaFields{"required": []string{"purpose"}, "properties": schemaFields{"purpose": enum("work"), "mode": enum("full"), "format": false}}}
		schema["if"] = schemaFields{"required": []string{"mode"}, "properties": schemaFields{"mode": enum("delta")}}
		schema["then"] = schemaFields{"required": []string{"baseline_id", "context_present"}}
		schema["else"] = schemaFields{"properties": schemaFields{"baseline_id": false, "context_present": false}}
	default:
		for _, c := range commands {
			if c.Name == op {
				d["status"] = "usage_only"
				d["command"] = c
				d["next"] = "No local stdin schema. Check the command guide and live capabilities."
				return emit()
			}
		}
		d["status"] = "unverified"
		d["next"] = "Unknown operation. Check capabilities."
		return emit()
	}
	for _, c := range commands {
		if c.Name == strings.Fields(cmd)[0] {
			schema["$schema"] = "https://json-schema.org/draft/2020-12/schema"
			d["status"] = "documented"
			d["command"] = cmd
			d["capability"] = permission
			d["effect"] = effect
			d["retry"] = retry
			d["readback"] = readback
			d["stdin_example"] = example
			d["schema_id"] = bindingDigest(op, schema)
			if len(args) == 2 {
				d["stdin_schema"] = schema
			}
			return emit()
		}
	}
	return invalid
}
