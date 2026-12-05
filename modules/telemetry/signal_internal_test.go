package telemetry

import "testing"

func TestSignalURLJoinsOneSlash(t *testing.T) {
	for endpoint, want := range map[string]string{
		"http://collector:4318":          "http://collector:4318/v1/traces",
		"http://collector:4318/":         "http://collector:4318/v1/traces",
		"https://otlp.example/api/otlp/": "https://otlp.example/api/otlp/v1/traces",
	} {
		if got := signalURL(endpoint, "/v1/traces"); got != want {
			t.Errorf("%s: %s, want %s", endpoint, got, want)
		}
	}
}
