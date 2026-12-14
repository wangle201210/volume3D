package volume3d

// relaxCrossings moves only vertices of intersecting triangles towards the
// one-ring average. Jacobi updates are simultaneous, so traversal order cannot
// influence the result. The original source mesh is never passed in here.
func (m *repairMesh) relaxCrossings(mesh []triangle) bool {
	boxes := make([]triangleBox, len(mesh))
	marked := make([]bool, len(m.points))
	used := 0
	for i, t := range mesh {
		boxes[i] = triangleBox{t, meshBounds(mesh[i : i+1])}
		for _, id := range m.faces[i] {
			if !marked[id] {
				marked[id] = true
				used++
			}
		}
	}
	idx := newTriangleIndex(boxes)
	active := make([]bool, len(mesh))
	moved := make(map[int]vector)
	step := min(0.04, m.span*0.0004)
	// Track a hard total work budget, including overlapping bounding boxes
	// that fail the narrow-phase test. Dense meshes must fail predictably.
	budget := 256 * len(mesh)
	const maxRounds = 12
	for round := 0; round <= maxRounds; round++ {
		clear(marked)
		for i := range mesh {
			if round > 0 && !active[i] {
				continue
			}
			if !m.markCrossings(&idx, i, 0, round == 0, marked, &budget) {
				return false
			}
		}
		count := 0
		for id, hit := range marked {
			if !hit {
				continue
			}
			count++
			if _, ok := moved[id]; !ok {
				moved[id] = m.points[id]
				if len(moved) > min(4096, used/50) {
					return false
				}
			}
		}
		if count == 0 {
			return true
		}
		if round == maxRounds {
			return false
		}
		m.changed = true
		// Every undirected edge has two opposite uses. Count the outgoing
		// one only, accumulating relative coordinates for translated meshes.
		type ring struct {
			sum    vector
			degree int
		}
		rings := make(map[int]ring, count)
		for i, f := range m.faces {
			active[i] = marked[f[0]] || marked[f[1]] || marked[f[2]]
			if !active[i] {
				continue
			}
			for j, id := range f {
				if !marked[id] {
					continue
				}
				r := rings[id]
				r.sum = r.sum.Add(m.points[f[(j+1)%3]].Sub(m.points[id]))
				r.degree++
				rings[id] = r
			}
		}
		for id, r := range rings {
			delta := r.sum.Scale(0.45 / float64(r.degree))
			if d := length(delta); d > step {
				delta = delta.Scale(step / d)
			}
			p := m.points[id].Add(delta)
			d := length(p.Sub(moved[id]))
			if !isFinite(d) || d > 10*step {
				return false
			}
			m.points[id] = p
		}
		for i, changed := range active {
			if !changed {
				continue
			}
			mesh[i] = m.triangle(m.faces[i])
			boxes[i] = triangleBox{mesh[i], meshBounds(mesh[i : i+1])}
		}
		idx.refitRepairBounds()
	}
	return false
}

// markCrossings visits the existing spatial index. After the first pass only
// faces incident to moved vertices can introduce or retain an intersection.
func (m *repairMesh) markCrossings(idx *triangleIndex, i, node int, first bool, marked []bool, budget *int) bool {
	*budget--
	if *budget < 0 {
		return false
	}
	n := idx.nodes[node]
	a := &idx.faces[i]
	if !boxesTouch(a.box, n.box, 0) {
		return true
	}
	if n.left >= 0 {
		return m.markCrossings(idx, i, n.left, first, marked, budget) && m.markCrossings(idx, i, n.right, first, marked, budget)
	}
	for _, j := range idx.indices[n.begin:n.end] {
		*budget--
		if *budget < 0 {
			return false
		}
		if j == i || first && j < i {
			continue
		}
		b := &idx.faces[j]
		if !boxesTouch(a.box, b.box, 0) || shareVertex(a.triangle, b.triangle) || !trianglesTouch(a.triangle, b.triangle) {
			continue
		}
		for _, v := range m.faces[i] {
			marked[v] = true
		}
		for _, v := range m.faces[j] {
			marked[v] = true
		}
	}
	return true
}

// refitRepairBounds keeps the same partition and refreshes its boxes from
// leaves to root. Rebuilding or sorting the index on each pass is unnecessary.
func (idx *triangleIndex) refitRepairBounds() {
	for i := len(idx.nodes) - 1; i >= 0; i-- {
		n := &idx.nodes[i]
		var b bounds
		if n.left < 0 {
			for _, j := range idx.indices[n.begin:n.end] {
				b.Add(idx.faces[j].box.Min)
				b.Add(idx.faces[j].box.Max)
			}
		} else {
			b = idx.nodes[n.left].box
			b.Add(idx.nodes[n.right].box.Min)
			b.Add(idx.nodes[n.right].box.Max)
		}
		n.box = b
	}
}
