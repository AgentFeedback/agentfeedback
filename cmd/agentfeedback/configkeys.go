package main

import (
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/agentfeedback/agentfeedback/v4/pkg/collect"
)

// docs/implementation-rules/cmd-agentfeedback.md#config-file
func checkConfigKeys(path string, problem func(error)) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, k := range unknownConfigKeys(data) {
		problem(errConfigUnknownKey(path, k))
	}
}

// docs/implementation-rules/cmd-agentfeedback.md#config-file
func unknownConfigKeys(data []byte) []string {
	var doc map[string]any
	if toml.Unmarshal(data, &doc) != nil {
		return nil
	}
	var out []string
	for table, known := range map[string][]string{
		"collect":  tomlKeys(reflect.TypeFor[collect.Policy]()),
		"context":  tomlKeys(reflect.TypeFor[collect.ContextConfig]()),
		"detect":   tomlKeys(reflect.TypeFor[detectConfig]()),
		"sessions": tomlKeys(reflect.TypeFor[sessionsConfig]()),
	} {
		sub, ok := doc[table].(map[string]any)
		if !ok {
			continue
		}
		for k := range sub {
			if !slices.ContainsFunc(known, func(n string) bool { return strings.EqualFold(n, k) }) {
				out = append(out, table+"."+k)
			}
		}
	}
	slices.Sort(out)

	return out
}

func tomlKeys(t reflect.Type) []string {
	var out []string
	for f := range t.Fields() {
		if name, _, _ := strings.Cut(f.Tag.Get("toml"), ","); name != "" && name != "-" {
			out = append(out, name)
		}
	}

	return out
}
