package db

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// Every ordinary way to print a value must hide the secret, also when it sits
// inside something else.
func TestSecretStaysHidden(t *testing.T) {
	const text = "hunter2"
	secret := NewSecret(text)
	nested := struct {
		Target
		List []Secret
		Map  map[string]Secret
		Ptr  *Secret
		own  Secret // fmt can't call methods on this one
	}{Target{Password: secret}, []Secret{secret}, map[string]Secret{"a": secret}, &secret, secret}

	var printed []string
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
		printed = append(printed, fmt.Sprintf(verb, secret), fmt.Sprintf(verb, nested))
	}
	encoded, err := json.Marshal(nested)
	if err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	slog.New(slog.NewTextHandler(&log, nil)).Info("x", "secret", secret, "nested", nested)
	slog.New(slog.NewJSONHandler(&log, nil)).Info("x", "secret", secret, "nested", nested)
	printed = append(printed, string(encoded), log.String(), fmt.Errorf("oops: %w", errors.New(fmt.Sprint(secret))).Error())

	for _, out := range printed {
		lower := strings.ToLower(out)
		for _, leak := range []string{text, fmt.Sprintf("%x", text), "104 117 110"} {
			if strings.Contains(lower, leak) {
				t.Errorf("secret leaked: %s", out)
			}
		}
	}
	if got := fmt.Sprint(secret); got != "[hidden]" {
		t.Errorf("prints as %q", got)
	}
	if got := secret.Reveal(); got != text {
		t.Errorf("Reveal() = %q", got)
	}
}
