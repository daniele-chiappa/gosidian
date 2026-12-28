package pipeline

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"

	starjson "go.starlark.net/lib/json"
	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"
	"go.starlark.net/syntax"
)

// The starlark node runs a small script for what the expressions do not
// cover: mapping fields, filtering a list, building a value. Starlark is
// deterministic and has no access to files, network or time unless the
// host gives it (ADR-035): here it gets only its input and the run's
// values, and json for convenience.
//
//   - id: pick
//     use: starlark
//     with:
//       input: "{{ convert.images }}"
//       code: |
//         output = [i for i in input if i["size"] > 1000]

func runStarlark(ctx context.Context, env *Env, with map[string]any) (any, error) {
	code, err := required(with, "code")
	if err != nil {
		return nil, err
	}
	in, err := toStar(with["input"])
	if err != nil {
		return nil, fmt.Errorf("with.input: %w", err)
	}
	all, err := toStar(map[string]any(env.Scope))
	if err != nil {
		return nil, fmt.Errorf("the run's values: %w", err)
	}
	all.Freeze()
	in.Freeze()
	thread := &starlark.Thread{
		Name: env.Run.ID + "/" + env.Node.ID,
		Load: func(*starlark.Thread, string) (starlark.StringDict, error) {
			return nil, errors.New("load is not available in a pipeline")
		},
		Print: func(_ *starlark.Thread, msg string) { env.Log.Info("starlark print", "msg", msg) },
	}
	thread.SetMaxExecutionSteps(env.Engine.cfg.StarlarkSteps)
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			thread.Cancel("the node's time is up")
		case <-done:
		}
	}()
	predeclared := starlark.StringDict{"input": in, "ctx": all, "json": starJSON(env.Engine.cfg.StarlarkSteps)}
	// A node's code is a short script, not a module: loops and ifs at the
	// top level, a name set again (md = md.replace(…) in a loop), while
	// and set are allowed. The step cap bounds it all the same.
	opts := &syntax.FileOptions{TopLevelControl: true, GlobalReassign: true, While: true, Set: true}
	globals, err := starlark.ExecFileOptions(opts, thread, env.Node.ID+".star", code, predeclared)
	if err != nil {
		var ee *starlark.EvalError
		if errors.As(err, &ee) {
			return nil, fmt.Errorf("starlark: %s", ee.Backtrace())
		}
		return nil, fmt.Errorf("starlark: %w", err)
	}
	out, ok := globals["output"]
	if !ok {
		return nil, errors.New("starlark: the script sets no output (output = …)")
	}
	o := starOutput{max: env.Engine.cfg.MaxOutputBytes}
	return o.value(out, 0)
}

// maxStarNesting is how deep the lists and dicts of a script's output may
// nest, and the JSON its json module reads and writes: a script can put a
// list in itself, and a walk of that has no end. A step's output is read
// back with encoding/json, which stops at 10000, and a run that waits for
// another holds the outputs of it in its own.
const maxStarNesting = 1000

var errStarNesting = fmt.Errorf("starlark: the value nests more than %d lists and dicts (one that holds itself does)", maxStarNesting)

// starJSON is starlark's json module with a limit on what it walks: the
// module's own functions have none, and a value too deep for the stack ends
// the process, not the script. A value is walked up to maxValues.
func starJSON(maxValues uint64) *starlarkstruct.Module {
	members := starlark.StringDict{}
	for name, f := range starjson.Module.Members {
		members[name] = f
	}
	wrap := func(name string, check func(starlark.Value) error) {
		f := members[name].(*starlark.Builtin)
		members[name] = starlark.NewBuiltin(f.Name(), func(thread *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
			if len(args) > 0 {
				if err := check(args[0]); err != nil {
					return nil, err
				}
			}
			return f.CallInternal(thread, args, kwargs)
		})
	}
	encodable := func(v starlark.Value) error {
		left := maxValues
		return checkStar(v, 0, &left, maxValues)
	}
	wrap("encode", encodable)
	wrap("encode_indent", encodable)
	wrap("decode", func(v starlark.Value) error {
		if s, ok := v.(starlark.String); ok && jsonNesting(string(s)) > maxStarNesting {
			return errStarNesting
		}
		return nil
	})
	return &starlarkstruct.Module{Name: "json", Members: members}
}

// checkStar walks v as json.encode does, and says whether it is too deep or
// holds more than max values (a list twice in another counts twice).
func checkStar(v starlark.Value, depth int, left *uint64, max uint64) error {
	if *left == 0 {
		return fmt.Errorf("starlark: the value holds more than %d values", max)
	}
	*left--
	it, ok := v.(starlark.Iterable)
	if !ok {
		return nil
	}
	if depth >= maxStarNesting {
		return errStarNesting
	}
	if m, ok := v.(starlark.IterableMapping); ok {
		for _, item := range m.Items() {
			if err := checkStar(item[1], depth+1, left, max); err != nil {
				return err
			}
		}
		return nil
	}
	iter := it.Iterate()
	defer iter.Done()
	var e starlark.Value
	for iter.Next(&e) {
		if err := checkStar(e, depth+1, left, max); err != nil {
			return err
		}
	}
	return nil
}

// jsonNesting is how deep the arrays and objects of a JSON text nest.
func jsonNesting(s string) int {
	deepest, depth, quoted := 0, 0, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[' || c == '{':
			depth++
			deepest = max(deepest, depth)
		case c == ']' || c == '}':
			depth--
		}
	}
	return deepest
}

// toStar is a JSON value as a Starlark value.
func toStar(v any) (starlark.Value, error) {
	switch t := v.(type) {
	case nil:
		return starlark.None, nil
	case bool:
		return starlark.Bool(t), nil
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1<<53 {
			return starlark.MakeInt64(int64(t)), nil
		}
		return starlark.Float(t), nil
	case int:
		return starlark.MakeInt(t), nil
	case int64:
		return starlark.MakeInt64(t), nil
	case string:
		return starlark.String(t), nil
	case []any:
		out := make([]starlark.Value, len(t))
		for i, e := range t {
			sv, err := toStar(e)
			if err != nil {
				return nil, err
			}
			out[i] = sv
		}
		return starlark.NewList(out), nil
	case map[string]any:
		d := starlark.NewDict(len(t))
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			sv, err := toStar(t[k])
			if err != nil {
				return nil, err
			}
			if err := d.SetKey(starlark.String(k), sv); err != nil {
				return nil, err
			}
		}
		return d, nil
	default:
		return nil, fmt.Errorf("a value of type %T", v)
	}
}

// starOutput makes a script's output a JSON value, of at most max bytes: a
// list twice in another is written twice, and a few lines of script hold
// more than the memory does.
type starOutput struct{ max, size int }

// add counts n bytes the value takes in JSON at the least.
func (o *starOutput) add(n int) error {
	if o.size += n; o.size > o.max {
		return fmt.Errorf("the output is too large, at most %d bytes: write large content to a note and pass its path", o.max)
	}
	return nil
}

// value is v as a JSON value, depth lists and dicts inside the output.
func (o *starOutput) value(v starlark.Value, depth int) (any, error) {
	if depth > maxStarNesting {
		return nil, errStarNesting
	}
	switch t := v.(type) {
	case starlark.NoneType:
		return nil, o.add(len("null"))
	case starlark.Bool:
		return bool(t), o.add(len("true"))
	case starlark.Int:
		if i, ok := t.Int64(); ok {
			return float64(i), o.add(1)
		}
		return nil, errors.New("starlark: an integer too large for JSON")
	case starlark.Float:
		return float64(t), o.add(1)
	case starlark.String:
		return string(t), o.add(len(t) + 2)
	case *starlark.List:
		return o.list(t.Len(), t.Index, depth)
	case starlark.Tuple:
		return o.list(len(t), t.Index, depth)
	case *starlark.Dict:
		// The braces, and the commas between the items.
		if err := o.add(1 + max(t.Len(), 1)); err != nil {
			return nil, err
		}
		out := map[string]any{}
		for _, item := range t.Items() {
			k, ok := item[0].(starlark.String)
			if !ok {
				return nil, fmt.Errorf("starlark: a dict key of type %s, JSON wants strings", item[0].Type())
			}
			if err := o.add(len(k) + 3); err != nil {
				return nil, err
			}
			x, err := o.value(item[1], depth+1)
			if err != nil {
				return nil, err
			}
			out[string(k)] = x
		}
		return out, nil
	default:
		return nil, fmt.Errorf("starlark: a value of type %s cannot be an output", v.Type())
	}
}

func (o *starOutput) list(n int, at func(int) starlark.Value, depth int) (any, error) {
	// The brackets, and the commas between the elements.
	if err := o.add(1 + max(n, 1)); err != nil {
		return nil, err
	}
	out := make([]any, n)
	for i := range out {
		x, err := o.value(at(i), depth+1)
		if err != nil {
			return nil, err
		}
		out[i] = x
	}
	return out, nil
}
