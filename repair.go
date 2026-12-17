package volume3d

import (
	"maps"
	"math"
	"slices"
)

// Repair is a second chance for local defects, never a general remesher.
// Bound extra memory on malformed inputs independently of the strict path.
func withinRepairBudget(faces int) bool {
	return faces >= 4 && faces <= 1_000_000
}

type facet [3]int

type repairMesh struct {
	points     []vector
	faces      []facet
	span       float64
	area       float64
	changed    bool
	planarFlip bool
}

func (m *repairMesh) triangle(f facet) triangle {
	return triangle{m.points[f[0]], m.points[f[1]], m.points[f[2]]}
}

func normal(t triangle) vector {
	return t[1].Sub(t[0]).Cross(t[2].Sub(t[0]))
}

func length(v vector) float64 { return math.Sqrt(v.Dot(v)) }

// Index exact positions only. Rounding or welding by tolerance could seal
// intentional gaps. Normalize cyclic rotations but preserve face orientation.
func indexRepairMesh(src []triangle) *repairMesh {
	m := &repairMesh{points: make([]vector, 0, len(src)/2+2), faces: make([]facet, 0, len(src))}
	ids := make(map[vector]int, len(src)/2)
	seen := make(map[facet]bool, len(src))
	for _, t := range src {
		var f facet
		for i, p := range t {
			if !isFinite(p[0]) || !isFinite(p[1]) || !isFinite(p[2]) {
				return nil
			}
			id, ok := ids[p]
			if !ok {
				// A closed triangulated shell normally uses F/2+2 points.
				// Stop early on large disconnected triangle soups.
				if len(m.points) >= len(src)+3 {
					return nil
				}
				id = len(m.points)
				ids[p] = id
				m.points = append(m.points, p)
			}
			f[i] = id
		}
		if f[0] == f[1] || f[1] == f[2] || f[2] == f[0] {
			continue
		}
		key := f
		for key[0] > key[1] || key[0] > key[2] {
			key = facet{key[1], key[2], key[0]}
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		m.faces = append(m.faces, f)
		m.area += length(normal(t)) / 2
	}
	m.changed = len(m.faces) != len(src)
	m.span = length(meshBounds(src).Size())
	if len(m.faces) < 4 || m.span <= 0 || !isFinite(m.span) || m.area <= 0 || !isFinite(m.area) {
		return nil
	}
	return m
}

// A collinear face splits the long edge of its opposite neighbor. Split that
// neighbor at the existing interior point, preserving its outline and area.
// A short chain can require a second pass, from its longest edge inwards.
func (m *repairMesh) splitFlatFaces() bool {
	for pass := 0; pass <= 8; pass++ {
		type split struct{ face, middle int }
		flat := make(map[edge]split)
		for i, f := range m.faces {
			t := m.triangle(f)
			if normal(t) != (vector{}) {
				continue
			}
			longest := -1.0
			var key edge
			var mid int
			for j, a := range f {
				b := f[(j+1)%3]
				if d := length(m.points[b].Sub(m.points[a])); d > longest {
					longest = d
					key = edge{b, a}
					mid = f[(j+2)%3]
				}
			}
			if _, dup := flat[key]; dup || len(flat) >= 1024 {
				return false
			}
			flat[key] = split{i, mid}
		}
		if len(flat) == 0 {
			return true
		}
		progress := false
		for i, f := range m.faces {
			for j, a := range f {
				b, c := f[(j+1)%3], f[(j+2)%3]
				s, ok := flat[edge{a, b}]
				if !ok || c == s.middle || normal(m.triangle(f)) == (vector{}) {
					continue
				}
				m.faces[i] = facet{a, s.middle, c}
				m.faces[s.face] = facet{s.middle, b, c}
				m.changed = true
				delete(flat, edge{a, b})
				progress = true
				break
			}
		}
		if !progress {
			return false
		}
	}
	return false
}

func repairedSTLVolume(src []triangle) (float64, bool) {
	if !withinRepairBudget(len(src)) {
		return 0, false
	}
	m := indexRepairMesh(src)
	if m == nil || !m.splitFlatFaces() || !m.closeSurface() {
		return 0, false
	}
	mesh := make([]triangle, len(m.faces))
	for i, f := range m.faces {
		mesh[i] = m.triangle(f)
	}
	// Require one connected orientable shell. Never move, merge or discard
	// a separate component or cavity to make an invalid file pass.
	// closeSurface has already paired the edges. Compute an independent
	// pre-relaxation drift check without rebuilding a second topology map.
	before := signedRepairVolume(mesh)
	if !isFinite(before) || before == 0 {
		return 0, false
	}
	// A planar flip preserves the surface boundary exactly. Send it directly
	// through strict validation without applying any additional displacement.
	if !m.planarFlip && (!m.relaxCrossings(mesh) || !m.changed) {
		return 0, false
	}
	var area float64
	for _, t := range mesh {
		area += length(normal(t)) / 2
	}
	if !isFinite(area) || math.Abs(area-m.area) > m.area*0.002 || meshBounds(mesh) != meshBounds(src) {
		return 0, false
	}
	volume, err := unionMeshes([][]triangle{mesh}, true)
	if err != nil || math.Abs(volume-math.Abs(before)) > volume*0.001 {
		return 0, false
	}
	return volume, true
}

// signedRepairVolume is only a rejection guard. The final measurement
// always goes through unionMeshes and the native solid backend.
func signedRepairVolume(mesh []triangle) float64 {
	ref := mesh[0][0]
	var sum, correction float64
	for _, t := range mesh {
		y := t[0].Sub(ref).Dot(t[1].Sub(ref).Cross(t[2].Sub(ref)))/6 - correction
		next := sum + y
		correction = (next - sum) - y
		sum = next
	}
	return sum
}

// Each signed face index encodes the direction along the undirected edge.
type seam struct {
	first, second int
	count         int
}

func side(a, b int) (edge, int) {
	if a > b {
		return edge{b, a}, -1
	}
	return edge{a, b}, 1
}

func (m *repairMesh) seams() map[edge]seam {
	edges := make(map[edge]seam, len(m.faces)*3/2)
	for i, f := range m.faces {
		for j, a := range f {
			k, sign := side(a, f[(j+1)%3])
			e := edges[k]
			e.count++
			if e.count == 1 {
				e.first = (i + 1) * sign
			} else if e.count == 2 {
				e.second = (i + 1) * sign
			}
			edges[k] = e
		}
	}
	return edges
}

// Partition along properly paired edges only. A candidate patch may close
// exactly the exposed outline of the main sheet. Reject ambiguous alternatives.
func (m *repairMesh) closeSurface() bool {
	edges := m.seams()
	parent := make([]int, len(m.faces))
	for i := range parent {
		parent[i] = i
	}
	root := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	for _, e := range edges {
		if e.count != 2 || (e.first > 0) == (e.second > 0) {
			continue
		}
		a, b := e.first, e.second
		if a < 0 {
			a, b = b, a
		}
		parent[root(a-1)] = root(-b - 1)
	}
	sizes := make([]int, len(parent))
	main := -1
	for i := range parent {
		p := root(i)
		sizes[p]++
		if main < 0 || sizes[p] > sizes[main] {
			main = p
		}
	}
	if sizes[main] == len(parent) {
		if !m.fillGaps(edges) {
			return false
		}
		// Reuse the seam index only when no earlier repair changed topology.
		if !m.changed {
			m.planarFlip = m.flipSliver(edges)
		}
		return true
	}
	if len(parent)-sizes[main] > min(2048, max(1, len(parent)/100)) {
		return false
	}
	patches := map[int][]facet{}
	body := m.faces[:0]
	for i, f := range m.faces {
		p := root(i)
		if p == main {
			body = append(body, f)
		} else {
			patches[p] = append(patches[p], f)
		}
	}
	m.faces = body
	border := m.seams()
	holes := 0
	for _, e := range border {
		if e.count == 1 {
			holes++
		} else if e.count != 2 || (e.first > 0) == (e.second > 0) {
			return false
		}
	}
	var capFaces []facet
	for _, patch := range patches {
		part := repairMesh{points: m.points, faces: patch}
		shared, matched, boundary := 0, 0, 0
		var box bounds
		for e, u := range part.seams() {
			box.Add(m.points[e.A])
			box.Add(m.points[e.B])
			if u.count != 1 {
				if u.count != 2 || (u.first > 0) == (u.second > 0) {
					return false
				}
				continue
			}
			boundary++
			if other, ok := border[e]; ok {
				shared++
				if other.count == 1 && (other.first > 0) != (u.first > 0) {
					matched++
				}
			}
		}
		// Only small, attached open fragments can be discarded. Do not
		// discard a detached sheet, a closed solid or a second sizeable part.
		if shared == 0 || length(box.Size()) > min(3, m.span*0.025) {
			return false
		}
		if holes > 0 && matched == holes && matched == boundary {
			if capFaces != nil {
				return false
			}
			capFaces = patch
		}
	}
	if holes > 0 && capFaces == nil {
		return false
	}
	m.faces = append(body, capFaces...)
	m.changed = m.changed || len(m.faces) != len(parent)
	return true
}

// Fill only tiny, unbranched triangular pinholes. Larger or ambiguous openings
// need an explicit decision about design intent.
func (m *repairMesh) fillGaps(edges map[edge]seam) bool {
	next := map[int]int{}
	for e, u := range edges {
		if u.count == 2 && (u.first > 0) != (u.second > 0) {
			continue
		}
		if u.count != 1 || len(next) >= 96 {
			return false
		}
		a, b := e.A, e.B
		if u.first > 0 {
			a, b = b, a
		}
		if _, used := next[a]; used {
			return false
		}
		next[a] = b
	}
	limit := min(0.5, m.span*0.01)
	for _, a := range slices.Sorted(maps.Keys(next)) {
		b, ok := next[a]
		if !ok {
			continue
		}
		c, ok := next[b]
		if !ok {
			return false
		}
		if end, ok := next[c]; !ok || end != a {
			return false
		}
		f := facet{a, b, c}
		for i, id := range f {
			if length(m.points[id].Sub(m.points[f[(i+1)%3]])) > limit {
				return false
			}
			delete(next, id)
		}
		m.faces = append(m.faces, f)
		m.changed = true
	}
	return len(next) == 0
}

// flipSliver replaces one folded diagonal in an otherwise closed mesh.
// Only an exactly planar triangle with its tip strictly inside the opposing
// face qualifies. The two new faces must both follow the larger face.
// Stop after one flip: the seam index describes the original triangles.
func (m *repairMesh) flipSliver(edges map[edge]seam) bool {
	// Limit the inverted height to 10 microns and 0.01% of the model span.
	limit := min(0.01, m.span*0.0001)
	for i, f := range m.faces {
		t := m.triangle(f)
		n := normal(t)
		longest := 0.0
		var k int
		for j, p := range t {
			d := p.Sub(t[(j+1)%3])
			if d.Dot(d) > longest {
				longest, k = d.Dot(d), j
			}
		}
		if n.Dot(n) > limit*limit*longest {
			continue
		}
		a, b, c := f[k], f[(k+1)%3], f[(k+2)%3]
		key, sign := side(a, b)
		// fillGaps verified two opposite uses of every edge. Select the
		// neighbor traversing b -> a, and its remaining vertex d.
		pair := edges[key]
		other := pair.first
		if other == (i+1)*sign {
			other = pair.second
		}
		j := -other*sign - 1
		g := m.faces[j]
		d := g[(slices.Index(g[:], a)+1)%3]
		diagonal, _ := side(c, d)
		if _, exists := edges[diagonal]; exists {
			continue
		}
		ref := normal(m.triangle(g))
		if n.Dot(ref) >= 0 || ref.Dot(m.points[c].Sub(m.points[a])) != 0 || n.Cross(ref) != (vector{}) {
			continue
		}
		u, v := facet{b, c, d}, facet{a, d, c}
		if normal(m.triangle(u)).Dot(ref) > 0 && normal(m.triangle(v)).Dot(ref) > 0 {
			m.faces[i], m.faces[j] = u, v
			return true
		}
	}
	return false
}
