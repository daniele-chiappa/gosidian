package pipeline

import (
	"errors"
	"fmt"
	"strings"
)

var errNoSecrets = errors.New("secrets are not configured on this server (GOSIDIAN_SECRETS_KEY)")

// cutSecretHeader reads the secret_header of an http.request,
// Header=secret_name.
func cutSecretHeader(s string) (header, secret string, ok bool) {
	header, secret, ok = strings.Cut(s, "=")
	return strings.TrimSpace(header), strings.TrimSpace(secret), ok
}

// CheckSecrets asks check of each secret the pipeline's nodes name, and
// returns the first error, with its node. A name made by an expression is
// known only when its node runs. A pipeline with such an error starts all
// the same, and fails at the node: one that did not start at its hour would
// leave no run to say so.
func (s *Spec) CheckSecrets(check func(name string) error) error {
	for _, n := range s.Nodes {
		if n.Use != "http.request" {
			continue
		}
		_, name, ok := cutSecretHeader(str(n.With, "secret_header"))
		if !ok || strings.Contains(name, "{{") {
			continue
		}
		if err := check(name); err != nil {
			return fmt.Errorf("node %s: %w", n.ID, err)
		}
	}
	return nil
}

// CheckSecret says why a note of project would not get the secret name; nil
// when it would.
func (e *Engine) CheckSecret(project, name string) error {
	if e.secrets == nil {
		return errNoSecrets
	}
	return e.secrets.CheckFor(project, name)
}
