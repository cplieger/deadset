package exempt

// components hands found each cycle of the graph that next spans from start, a vertex on
// no cycle as one alone, once every vertex the cycle leads to is answered (Tarjan's
// algorithm, https://doi.org/10.1137/0201010, with a stack of its own in place of
// recursion). It does not enter a vertex that is answered already.
func components[V comparable](start V, next func(V) []V, answered func(V) bool, found func(members []V)) {
	type visit struct {
		vertex V
		next   []V // the vertices it leads to that are not followed yet
	}
	order, low := make(map[V]int), make(map[V]int)
	var open []V // the vertices whose cycle is not known yet
	enter := func(v V) visit {
		order[v], low[v] = len(order), len(order)
		open = append(open, v)
		return visit{vertex: v, next: next(v)}
	}
	for path := []visit{enter(start)}; len(path) > 0; {
		at := &path[len(path)-1]
		if len(at.next) > 0 {
			to := at.next[0]
			at.next = at.next[1:]
			if seen, visited := order[to]; answered(to) {
				continue
			} else if visited {
				low[at.vertex] = min(low[at.vertex], seen)
			} else {
				path = append(path, enter(to))
			}
			continue
		}
		done := at.vertex
		path = path[:len(path)-1]
		if len(path) > 0 {
			above := path[len(path)-1].vertex
			low[above] = min(low[above], low[done])
		}
		if low[done] == order[done] {
			first := len(open) - 1
			for open[first] != done {
				first--
			}
			found(open[first:])
			open = open[:first]
		}
	}
}
