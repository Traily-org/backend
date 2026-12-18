//go:build microcks

package http

import (
	"bytes"
	"encoding/json"
	"io"
	nethttp "net/http"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// These tests call a Microcks instance that has imported openapi.yaml, and
// check that it answers each named example as written in the spec. They
// catch what the unit tests of openapi_examples_test.go cannot see: an
// import that Microcks rejects, a dispatcher that picks the wrong example, a
// $ref that it does not resolve.
//
// Run them with: task mock && task test:mock (MICROCKS_URL defaults to
// http://localhost:8585).

func TestMicrocks_AnswersEveryNamedExample(t *testing.T) {
	base := mockBaseURL(t)
	client := &nethttp.Client{Timeout: 10 * time.Second}
	components := parseSpec(t).Components

	count := 0
	for _, o := range specOperations(t) {
		method, path, _ := strings.Cut(o.id, " ")
		for name, statuses := range o.responseExamples() {
			count++
			t.Run(o.id+" "+name, func(t *testing.T) {
				req := buildExampleRequest(t, components, o, method, base+path, name)
				resp, err := client.Do(req)
				if err != nil {
					t.Fatalf("call the mock: %v", err)
				}
				body, err := io.ReadAll(resp.Body)
				_ = resp.Body.Close()
				if err != nil {
					t.Fatalf("read the mock's answer: %v", err)
				}

				want, _ := strconv.Atoi(statuses[0])
				if resp.StatusCode != want {
					t.Fatalf("status = %d, want %d (body: %s)", resp.StatusCode, want, body)
				}
				checkExampleBody(t, components, o, statuses[0], name, body)
			})
		}
	}
	if count == 0 {
		t.Fatal("no named example found in the spec")
	}
}

// mockBaseURL returns the URL Microcks serves the spec at, for example
// http://localhost:8585/rest/Traily+API/1.0.0.
func mockBaseURL(t *testing.T) string {
	t.Helper()

	var doc struct {
		Info struct {
			Title   string `yaml:"title"`
			Version string `yaml:"version"`
		} `yaml:"info"`
	}
	if err := yaml.Unmarshal(openAPISpec, &doc); err != nil {
		t.Fatalf("parse info: %v", err)
	}

	host := os.Getenv("MICROCKS_URL")
	if host == "" {
		host = "http://localhost:8585"
	}
	return strings.TrimSuffix(host, "/") + "/rest/" + url.QueryEscape(doc.Info.Title) + "/" + doc.Info.Version
}

// buildExampleRequest builds the request of the example name: its path,
// query and header parameters, and its body. An example without request
// values (the fallback of a FALLBACK dispatcher, or an operation without
// parameters) gets a bare request.
func buildExampleRequest(t *testing.T, components map[string]map[string]any, o specOperation, method, rawURL, name string) *nethttp.Request {
	t.Helper()

	query := url.Values{}
	headers := nethttp.Header{}
	for _, p := range o.parameters {
		ex, ok := exampleValue(components, asMap(p["examples"]), name)
		if !ok {
			continue
		}
		value := toString(ex)
		paramName, _ := p["name"].(string)
		switch p["in"] {
		case "path":
			rawURL = strings.ReplaceAll(rawURL, "{"+paramName+"}", url.PathEscape(value))
		case "query":
			query.Set(paramName, value)
		case "header":
			headers.Set(paramName, value)
		}
	}
	if strings.Contains(rawURL, "{") {
		t.Fatalf("example %q has no value for a path parameter of %s", name, rawURL)
	}
	if len(query) > 0 {
		rawURL += "?" + query.Encode()
	}

	var body io.Reader
	requestBody := asMap(o.op["requestBody"])
	for mediaType, media := range asMap(requestBody["content"]) {
		ex, ok := exampleValue(components, asMap(asMap(media)["examples"]), name)
		if !ok {
			continue
		}
		raw, err := json.Marshal(ex)
		if err != nil {
			t.Fatalf("encode the request example: %v", err)
		}
		body = bytes.NewReader(raw)
		headers.Set("Content-Type", mediaType)
	}

	req, err := nethttp.NewRequest(method, rawURL, body)
	if err != nil {
		t.Fatalf("build the request: %v", err)
	}
	for k, v := range headers {
		req.Header[k] = v
	}
	return req
}

// checkExampleBody compares the mock's body with the response example. A
// response listed in x-microcks-refs has no body.
func checkExampleBody(t *testing.T, components map[string]map[string]any, o specOperation, status, name string, got []byte) {
	t.Helper()

	content := asMap(asMap(asMap(o.op["responses"])[status])["content"])
	if len(content) == 0 {
		if len(bytes.TrimSpace(got)) != 0 {
			t.Errorf("body = %s, want none", got)
		}
		return
	}

	for mediaType, media := range content {
		want, ok := exampleValue(components, asMap(asMap(media)["examples"]), name)
		if !ok {
			continue
		}
		if !strings.Contains(mediaType, "json") {
			if strings.TrimSpace(string(got)) != strings.TrimSpace(toString(want)) {
				t.Errorf("body differs from the %s example %q", mediaType, name)
			}
			return
		}

		var gotValue any
		if err := json.Unmarshal(got, &gotValue); err != nil {
			t.Fatalf("body is not JSON: %v (%s)", err, got)
		}
		if !reflect.DeepEqual(gotValue, normalizeJSON(t, want)) {
			wantJSON, _ := json.Marshal(want)
			t.Errorf("body = %s\nwant %s", got, wantJSON)
		}
		return
	}
	t.Errorf("no response example %q in %s", name, status)
}

// exampleValue returns the value of the example name, following a $ref to
// components/examples.
func exampleValue(components map[string]map[string]any, examples map[string]any, name string) (any, bool) {
	ex, ok := examples[name]
	if !ok {
		return nil, false
	}
	m := asMap(ex)
	if ref, ok := m["$ref"].(string); ok {
		m = asMap(components["examples"][strings.TrimPrefix(ref, "#/components/examples/")])
	}
	value, ok := m["value"]
	return value, ok
}

// normalizeJSON turns a YAML value into what encoding/json decodes, so that
// numbers compare as float64.
func normalizeJSON(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("encode the example: %v", err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode the example: %v", err)
	}
	return out
}

func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	raw, _ := json.Marshal(v)
	return string(raw)
}
