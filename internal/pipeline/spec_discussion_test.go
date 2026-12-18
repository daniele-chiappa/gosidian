package pipeline

import (
	"strings"
	"testing"
)

func TestSpec_DiscussionTrigger(t *testing.T) {
	s, err := Parse("trigger: {on: discussion, team: squadra, roles: [dev]}\nnodes:\n  - {id: reply, use: discussion.reply}\n", NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	if s.Trigger.On != TriggerDiscussion || len(s.Trigger.Events) != 1 || s.Trigger.Events[0] != EventMessage {
		t.Errorf("trigger = %+v", s.Trigger)
	}
	if !s.Trigger.TakesDiscussion(EventMessage, "p/squadra.md", "dev") || s.Trigger.TakesDiscussion(EventMessage, "p/squadra.md", "capo") ||
		s.Trigger.TakesDiscussion(EventLimit, "p/squadra.md", "") || s.Trigger.TakesDiscussion(EventMessage, "p/altra.md", "dev") {
		t.Error("takes")
	}
	s, err = Parse("trigger: {on: discussion, events: [limit]}\nnodes:\n  - {id: a, use: note.read, with: {path: x}}\n", NewRegistry())
	if err != nil || !s.Trigger.TakesDiscussion(EventLimit, "p/any.md", "") {
		t.Errorf("limit: %v %+v", err, s)
	}
	for src, want := range map[string]string{
		"trigger: {on: discussion, events: [ready]}\nnodes: [{id: a, use: discussion.reply}]\n":   "event \"ready\" is message or limit",
		"trigger: {on: discussion, coordinator: true}\nnodes: [{id: a, use: discussion.reply}]\n": "coordinator is for the task trigger",
		"trigger: {on: manual, team: squadra}\nnodes: [{id: a, use: discussion.reply}]\n":         "team, roles and events are for the task and discussion triggers",
		"trigger: {on: discussion, roles: [Dev]}\nnodes: [{id: a, use: discussion.reply}]\n":      "role \"Dev\"",
	} {
		if _, err := Parse(src, NewRegistry()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", src, err, want)
		}
	}
}
