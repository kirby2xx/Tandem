package main

import "testing"

func TestPublisherHash(t *testing.T) {
	for p, want := range map[string]string{
		"CN=Microsoft Corporation, O=Microsoft Corporation, L=Redmond, S=Washington, C=US": "8wekyb3d8bbwe",
		"CN=Microsoft Windows, O=Microsoft Corporation, L=Redmond, S=Washington, C=US":     "cw5n1h2txyewy",
	} {
		if got := publisherHash(p); got != want {
			t.Errorf("%s: %s, want %s", p, got, want)
		}
	}
}
