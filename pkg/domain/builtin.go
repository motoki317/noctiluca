package domain

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/motoki317/noctiluca/prompts"
)

func Builtin(provider, name string, handler func(context.Context, json.RawMessage) (json.RawMessage, error)) Tool {
	data, err := prompts.Files.ReadFile("tools/" + provider + "/" + name + ".json")
	if err != nil {
		panic(err)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, data); err != nil {
		panic(err)
	}
	var tool Tool
	decoder := json.NewDecoder(&compact)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&tool); err != nil {
		panic(err)
	}
	tool.Name = name
	tool.Handler = handler
	return tool
}

type Arguments struct {
	Properties map[string]json.RawMessage
	Required   []string
}

func (t Tool) Arguments() Arguments {
	var args Arguments
	if err := json.Unmarshal(t.InputSchema, &args); err != nil {
		panic(err)
	}
	return args
}
