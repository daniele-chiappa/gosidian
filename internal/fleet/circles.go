package fleet

import (
	"slices"
	"strings"
)

// Circle is a group of open tasks none of which can start before itself:
// Loop is a shortest way round from the first of them by path, each
// depending on the next and the last on the first; Rest the other tasks of
// the group, by path, whose own ways round cross it.
type Circle struct {
	Loop []string
	Rest []string
}

// Circles are the groups of tasks that wait for themselves through their
// depends_on, one for each, by the path of their first task. A closed task
// waits for nothing, and one that is not among tasks is nobody's way round.
// The time grows with the tasks and their dependencies.
func Circles(tasks []Task) []Circle {
	index := make(map[string]int, len(tasks))
	var open []Task
	for _, t := range tasks {
		if _, dup := index[t.Path]; dup || Ended(t.Status) || len(t.DependsOn) == 0 {
			continue
		}
		index[t.Path] = len(open)
		open = append(open, t)
	}
	next := make([][]int, len(open))
	for i, t := range open {
		for _, d := range t.DependsOn {
			if j, ok := index[d]; ok {
				next[i] = append(next[i], j)
			}
		}
	}
	var out []Circle
	for _, group := range components(next) {
		if len(group) == 1 && !slices.Contains(next[group[0]], group[0]) {
			continue
		}
		slices.SortFunc(group, func(a, b int) int { return strings.Compare(open[a].Path, open[b].Path) })
		var c Circle
		in := make(map[int]bool, len(group))
		for _, i := range group {
			in[i] = true
		}
		for _, i := range wayRound(next, in, group[0]) {
			c.Loop = append(c.Loop, open[i].Path)
			delete(in, i)
		}
		for _, i := range group {
			if in[i] {
				c.Rest = append(c.Rest, open[i].Path)
			}
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b Circle) int { return strings.Compare(a.Loop[0], b.Loop[0]) })
	return out
}

// wayRound is a shortest way from start back to itself among the nodes of in.
func wayRound(next [][]int, in map[int]bool, start int) []int {
	from := map[int]int{}
	for queue := []int{start}; len(queue) > 0; queue = queue[1:] {
		i := queue[0]
		for _, j := range next[i] {
			if j == start {
				way := []int{i}
				for i != start {
					i = from[i]
					way = append(way, i)
				}
				slices.Reverse(way)
				return way
			}
			if _, seen := from[j]; !seen && in[j] {
				from[j] = i
				queue = append(queue, j)
			}
		}
	}
	return []int{start}
}

// components are the strongly connected components of the graph next
// (Tarjan's algorithm, on a stack of its own: a chain is as long as a
// project's tasks).
func components(next [][]int) [][]int {
	type frame struct{ node, edge int }
	order, low := make([]int, len(next)), make([]int, len(next))
	on := make([]bool, len(next))
	var out [][]int
	var stack []int
	var calls []frame
	n := 0
	enter := func(i int) {
		n++
		order[i], low[i], on[i] = n, n, true
		stack = append(stack, i)
		calls = append(calls, frame{node: i})
	}
	for root := range next {
		if order[root] != 0 {
			continue
		}
		enter(root)
		for len(calls) > 0 {
			f := &calls[len(calls)-1]
			i := f.node
			if f.edge < len(next[i]) {
				j := next[i][f.edge]
				f.edge++
				if order[j] == 0 {
					enter(j)
				} else if on[j] {
					low[i] = min(low[i], order[j])
				}
				continue
			}
			calls = calls[:len(calls)-1]
			if len(calls) > 0 {
				up := calls[len(calls)-1].node
				low[up] = min(low[up], low[i])
			}
			if low[i] != order[i] {
				continue
			}
			// From the top: a long chain has as many components as tasks.
			at := len(stack)
			for last := -1; last != i; {
				at--
				last = stack[at]
				on[last] = false
			}
			out = append(out, slices.Clone(stack[at:]))
			stack = stack[:at]
		}
	}
	return out
}
