package chatbot

// SecretProblems are the secrets the bot names that a note of its project
// may not use, as check says of each name.
func (s Spec) SecretProblems(check func(name string) error) []Problem {
	var out []Problem
	add := func(where, name string) {
		if err := check(name); err != nil {
			out = append(out, Problem{Msg: where + ": " + err.Error()})
		}
	}
	for _, k := range s.Access.Keys {
		add("access.keys, "+k.Name, k.Secret)
	}
	if s.Access.Signed != "" {
		add("access.signed", s.Access.Signed)
	}
	return out
}
