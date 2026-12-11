package http

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// The front-end tests mock the API with Microcks, which only answers the
// named examples of this spec: a request example and a response example
// with the same name make one mocked exchange. These tests keep every
// operation mockable. See README.md, "Exemples OpenAPI et Microcks".

// specOperation is an operation of the spec, with what Microcks needs.
type specOperation struct {
	id         string // "METHOD /path", for messages.
	op         map[string]any
	parameters []map[string]any
}

func specOperations(t *testing.T) []specOperation {
	t.Helper()
	doc := parseSpec(t)

	var ops []specOperation
	for path, item := range doc.Paths {
		pathParams := asMaps(item["parameters"])
		for method, raw := range item {
			switch method {
			case "get", "put", "post", "delete", "patch":
			default:
				continue
			}
			op, _ := raw.(map[string]any)
			ops = append(ops, specOperation{
				id:         strings.ToUpper(method) + " " + path,
				op:         op,
				parameters: append(slices.Clone(pathParams), asMaps(op["parameters"])...),
			})
		}
	}
	slices.SortFunc(ops, func(a, b specOperation) int { return strings.Compare(a.id, b.id) })
	return ops
}

// requestExamples returns the example names of the parameters and of the
// request body.
func (o specOperation) requestExamples() []string {
	var names []string
	for _, p := range o.parameters {
		names = append(names, keys(p["examples"])...)
	}
	body, _ := o.op["requestBody"].(map[string]any)
	for _, media := range asMap(body["content"]) {
		names = append(names, keys(asMap(media)["examples"])...)
	}
	return unique(names)
}

// responseExamples maps each response example name to the statuses that
// use it. A response without a body names its examples in x-microcks-refs.
func (o specOperation) responseExamples() map[string][]string {
	names := map[string][]string{}
	for status, raw := range asMap(o.op["responses"]) {
		resp := asMap(raw)
		var inResponse []string
		for _, media := range asMap(resp["content"]) {
			inResponse = append(inResponse, keys(asMap(media)["examples"])...)
		}
		for _, ref := range asSlice(resp["x-microcks-refs"]) {
			if s, ok := ref.(string); ok {
				inResponse = append(inResponse, s)
			}
		}
		for _, name := range unique(inResponse) {
			names[name] = append(names[name], status)
		}
	}
	return names
}

// noContentRefs returns the names listed in x-microcks-refs.
func (o specOperation) noContentRefs() []string {
	var names []string
	for _, raw := range asMap(o.op["responses"]) {
		for _, ref := range asSlice(asMap(raw)["x-microcks-refs"]) {
			if s, ok := ref.(string); ok {
				names = append(names, s)
			}
		}
	}
	return names
}

// dispatcher returns the x-microcks-operation dispatcher and its rules.
func (o specOperation) dispatcher() (string, string) {
	ext := asMap(o.op["x-microcks-operation"])
	dispatcher, _ := ext["dispatcher"].(string)
	rules, _ := ext["dispatcherRules"].(string)
	return dispatcher, rules
}

// hasRequiredSelector reports whether a request carries a value Microcks
// can pick an example by without being told how: a path parameter or a
// required query parameter.
func (o specOperation) hasRequiredSelector() bool {
	for _, p := range o.parameters {
		in, _ := p["in"].(string)
		required, _ := p["required"].(bool)
		if in == "path" || (in == "query" && required) {
			return true
		}
	}
	return false
}

func TestOpenAPISpec_EveryOperationHasANamedResponseExample(t *testing.T) {
	for _, o := range specOperations(t) {
		if len(o.responseExamples()) == 0 {
			t.Errorf("%s: no named response example (examples: or x-microcks-refs:), Microcks cannot mock it", o.id)
		}
	}
}

func TestOpenAPISpec_ExampleNamesPairRequestsWithResponses(t *testing.T) {
	for _, o := range specOperations(t) {
		requests := o.requestExamples()
		responses := o.responseExamples()
		fallback := dispatcherFallback(t, o)

		for name, statuses := range responses {
			if len(statuses) > 1 {
				t.Errorf("%s: example %q is used by several responses %v, Microcks keeps only one", o.id, name, statuses)
			}
		}
		for _, name := range requests {
			if _, ok := responses[name]; !ok {
				t.Errorf("%s: request example %q has no response example of the same name", o.id, name)
			}
		}
		for _, name := range o.noContentRefs() {
			if !slices.Contains(requests, name) {
				t.Errorf("%s: x-microcks-refs names %q, which is not a request example", o.id, name)
			}
		}
		// An operation without parameters or body has nothing to pair: each
		// response example is its own exchange.
		if len(o.parameters) == 0 && o.op["requestBody"] == nil {
			continue
		}
		for name := range responses {
			if !slices.Contains(requests, name) && name != fallback {
				t.Errorf("%s: response example %q has no request example of the same name", o.id, name)
			}
		}
	}
}

func TestOpenAPISpec_OperationsWithSeveralExamplesTellMicrocksHowToChoose(t *testing.T) {
	for _, o := range specOperations(t) {
		responses := o.responseExamples()
		dispatcher, rules := o.dispatcher()

		if len(responses) > 1 && dispatcher == "" && !o.hasRequiredSelector() {
			t.Errorf("%s: %d examples but no x-microcks-operation dispatcher, Microcks would always answer the same one", o.id, len(responses))
		}

		for _, target := range dispatcherTargets(t, o.id, dispatcher, rules) {
			if _, ok := responses[target]; !ok {
				t.Errorf("%s: dispatcher rules name %q, which is not a response example", o.id, target)
			}
		}
	}
}

// dispatcherTargets returns the example names the dispatcher rules point to.
func dispatcherTargets(t *testing.T, id, dispatcher, rules string) []string {
	t.Helper()
	switch dispatcher {
	case "JSON_BODY":
		var r struct {
			Cases map[string]string `json:"cases"`
		}
		if err := json.Unmarshal([]byte(rules), &r); err != nil {
			t.Errorf("%s: JSON_BODY dispatcherRules are not valid JSON: %v", id, err)
			return nil
		}
		var targets []string
		for _, target := range r.Cases {
			targets = append(targets, target)
		}
		return targets
	case "FALLBACK":
		var r struct {
			Fallback string `json:"fallback"`
		}
		if err := json.Unmarshal([]byte(rules), &r); err != nil {
			t.Errorf("%s: FALLBACK dispatcherRules are not valid JSON: %v", id, err)
			return nil
		}
		return []string{r.Fallback}
	}
	return nil
}

// dispatcherFallback returns the example a FALLBACK dispatcher answers when
// nothing else matches, or "".
func dispatcherFallback(t *testing.T, o specOperation) string {
	t.Helper()
	dispatcher, rules := o.dispatcher()
	if dispatcher != "FALLBACK" {
		return ""
	}
	targets := dispatcherTargets(t, o.id, dispatcher, rules)
	if len(targets) == 0 {
		return ""
	}
	return targets[0]
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func asMaps(v any) []map[string]any {
	var maps []map[string]any
	for _, item := range asSlice(v) {
		if m, ok := item.(map[string]any); ok {
			maps = append(maps, m)
		}
	}
	return maps
}

func keys(v any) []string {
	var names []string
	for k := range asMap(v) {
		names = append(names, k)
	}
	return names
}

func unique(names []string) []string {
	slices.Sort(names)
	return slices.Compact(names)
}
