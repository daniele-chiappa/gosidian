package mcp

import (
	"context"
	"fmt"
	"strings"

	"github.com/gosidian/gosidian/internal/chatbot"
)

// noteChatProblems leaves a note on the current tool call for a ```chat
// block of the note just written that does not read as a bot (IMP-191), as
// noteGraphProblems does: it warns and does not refuse, and the lint rule
// chat-invalid lists it until it is fixed.
func (s *Server) noteChatProblems(ctx context.Context, rel string, content []byte) {
	if !strings.HasSuffix(strings.ToLower(rel), ".md") {
		return
	}
	spec, problems, ok := chatbot.FromNote(rel, content)
	if !ok {
		return
	}
	if len(problems) == 0 {
		s.noteChatSecrets(ctx, rel, spec)
		return
	}
	msgs := make([]string, 0, len(problems))
	for _, p := range problems {
		msgs = append(msgs, p.String())
	}
	addCallNote(ctx, fmt.Sprintf(
		"%s: the ```chat block does not read as a bot (%s). The note is saved as written; fix the block with memory_edit (fields: name, plugin, pipeline, title, welcome, scopes, access, sources, conversations, limits; docs/chat.md).",
		rel, strings.Join(msgs, "; ")))
}

// noteChatSecrets leaves a note for the secrets the bot of the note at rel
// names and its project does not have: it would not be configured.
func (s *Server) noteChatSecrets(ctx context.Context, rel string, spec chatbot.Spec) {
	if s.pipelines == nil {
		return
	}
	for _, p := range spec.SecretProblems(func(name string) error { return s.pipelines.CheckSecret(topLevelProject(rel), name) }) {
		addCallNote(ctx, fmt.Sprintf("%s: the bot will not be configured: %s. The note is saved as written.", rel, p.Msg))
	}
}
