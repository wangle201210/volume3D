package volume3d

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

type shell struct {
	mesh    []triangle
	box     bounds
	volume  float64
	parent  int
	depth   int
	winding int
	solid   int
}
type faceEdge struct{ a, b int }
type triangleBox struct {
	triangle triangle
	box      bounds
}

// unionMeshes preserves cavity orientation and repairs a reversed disconnected
// shell tree only for unitless STL/OBJ inputs. 3MF retains its Positive fill
// semantics. Every solid volume and union is evaluated by the native kernel.
func unionMeshes(meshes [][]triangle, repair bool) (float64, error) {
	var solids [][]triangle
	for i, mesh := range meshes {
		parts, err := prepareSolids(mesh, repair)
		if err != nil {
			return 0, fmt.Errorf("mesh instance %d: %w", i+1, err)
		}
		solids = append(solids, parts...)
	}
	if len(solids) == 0 {
		return 0, errors.New("no positive filled solids")
	}
	volume, err := nativeUnionVolume(solids)
	if err != nil {
		return 0, err
	}
	if !isFinite(volume) || volume <= 0 {
		return 0, errors.New("Boolean union returned an invalid volume")
	}
	return volume, nil
}

func prepareSolids(mesh []triangle, repair bool) ([][]triangle, error) {
	wholeVolume, err := signedMeshVolume(mesh)
	if err != nil {
		return nil, err
	}
	parts := connectedShells(mesh)
	shells := make([]shell, len(parts))
	for i, part := range parts {
		if selfIntersects(part) {
			return nil, fmt.Errorf("shell %d self-intersects or has non-adjacent touching faces", i+1)
		}
		// A single connected shell retains the original triangle order, so its
		// validated signed volume is exactly the whole-mesh result above.
		v := wholeVolume
		if len(parts) > 1 {
			v, err = signedMeshVolume(part)
			if err != nil {
				return nil, err
			}
		}
		if v == 0 || !isFinite(v) {
			return nil, fmt.Errorf("shell %d has zero or invalid signed volume", i+1)
		}
		shells[i] = shell{mesh: part, box: meshBounds(part), volume: v, parent: -1, solid: -1}
	}
	for i := range shells {
		for j := 0; j < i; j++ {
			a, b := &shells[i], &shells[j]
			if !boxesTouch(a.box, b.box, 0) {
				continue
			}
			if shellsIntersect(a.mesh, b.mesh) {
				return nil, errors.New("intersecting or touching shells inside one mesh require explicit mesh repair; no volume returned")
			}
		}
	}
	for i := range shells {
		for j := range shells {
			if i == j || math.Abs(shells[j].volume) <= math.Abs(shells[i].volume) {
				continue
			}
			if !boundsContains(shells[j].box, shells[i].box) {
				continue
			}
			inside, err := pointInside(shells[i].mesh[0][0], shells[j].mesh)
			if err != nil {
				return nil, err
			}
			if inside && (shells[i].parent < 0 || math.Abs(shells[j].volume) < math.Abs(shells[shells[i].parent].volume)) {
				shells[i].parent = j
			}
		}
	}
	order := make([]int, len(shells))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(i, j int) int {
		a, b := math.Abs(shells[i].volume), math.Abs(shells[j].volume)
		if a > b {
			return -1
		}
		if a < b {
			return 1
		}
		return 0
	})
	// A whole tree may have been globally reversed in STL/OBJ. Flip the tree
	// together, so a legitimate inner cavity is not accidentally filled.
	for _, i := range order {
		root := i
		for shells[root].parent >= 0 {
			root = shells[root].parent
		}
		if shells[root].volume < 0 {
			if !repair {
				return nil, errors.New("3MF outer shell has inward normals; repair the input orientation")
			}
			for j := range shells {
				r := j
				for shells[r].parent >= 0 {
					r = shells[r].parent
				}
				if r == root {
					shells[j].mesh = reverseMesh(shells[j].mesh)
					shells[j].volume = -shells[j].volume
				}
			}
		}
	}
	var solids [][]triangle
	for _, i := range order {
		s := &shells[i]
		before := 0
		if s.parent >= 0 {
			before = shells[s.parent].winding
			s.solid = shells[s.parent].solid
			s.depth = shells[s.parent].depth + 1
		}
		delta := 1
		if s.volume < 0 {
			delta = -1
		}
		s.winding = before + delta
		switch {
		case before <= 0 && s.winding > 0:
			s.solid = len(solids)
			solids = append(solids, append([]triangle(nil), s.mesh...))
		case before > 0 && s.winding <= 0:
			if s.solid < 0 {
				return nil, errors.New("cavity has no containing solid")
			}
			solids[s.solid] = append(solids[s.solid], s.mesh...)
		case s.winding < 0:
			return nil, errors.New("nested shell orientation produces negative filling")
		}
	}
	return solids, nil
}

// faceRoot compresses the path in an edge-connected face forest.
func faceRoot(parent []int, i int) int {
	for parent[i] != i {
		parent[i] = parent[parent[i]]
		i = parent[i]
	}
	return i
}

func connectedShells(mesh []triangle) [][]triangle {
	// signedMeshVolume has already verified exactly two uses per edge.
	ids := make(map[vector]int, len(mesh)/2+2)
	edges := make(map[faceEdge]int, len(mesh)*3/2)
	parent := make([]int, len(mesh))
	for i := range parent {
		parent[i] = i
	}
	find := func(i int) int { return faceRoot(parent, i) }
	for i, t := range mesh {
		var vi [3]int
		for j, p := range t {
			id, ok := ids[p]
			if !ok {
				id = len(ids)
				ids[p] = id
			}
			vi[j] = id
		}
		for j := range 3 {
			a, b := vi[j], vi[(j+1)%3]
			if a > b {
				a, b = b, a
			}
			key := faceEdge{a, b}
			if other, ok := edges[key]; ok {
				parent[find(i)] = find(other)
			} else {
				edges[key] = i
			}
		}
	}
	// A single component is already in the desired order. The consumer
	// treats it as read-only (reverseMesh and solid assembly each copy).
	if len(mesh) > 0 {
		first := find(0)
		single := true
		for i := 1; i < len(mesh); i++ {
			if find(i) != first {
				single = false
				break
			}
		}
		if single {
			return [][]triangle{mesh}
		}
	}
	index := make(map[int]int)
	var out [][]triangle
	for i, t := range mesh {
		root := find(i)
		k, ok := index[root]
		if !ok {
			k = len(out)
			index[root] = k
			out = append(out, nil)
		}
		out[k] = append(out[k], t)
	}
	return out
}

func meshBounds(mesh []triangle) bounds {
	var b bounds
	for _, t := range mesh {
		for _, p := range t {
			b.Add(p)
		}
	}
	return b
}
func boundsContains(a, b bounds) bool {
	for i := range 3 {
		if a.Min[i] > b.Min[i] || a.Max[i] < b.Max[i] {
			return false
		}
	}
	return true
}
func boxesTouch(a, b bounds, tol float64) bool {
	for i := range 3 {
		if a.Max[i] < b.Min[i]-tol || b.Max[i] < a.Min[i]-tol {
			return false
		}
	}
	return true
}
func reverseMesh(mesh []triangle) []triangle {
	out := slices.Clone(mesh)
	for i := range out {
		out[i][1], out[i][2] = out[i][2], out[i][1]
	}
	return out
}
func isFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// A winding-number point test avoids choosing a ray that happens to hit an edge.
func pointInside(p vector, mesh []triangle) (bool, error) {
	var sum float64
	for _, t := range mesh {
		a, b, c := t[0].Sub(p), t[1].Sub(p), t[2].Sub(p)
		la, lb, lc := math.Sqrt(a.Dot(a)), math.Sqrt(b.Dot(b)), math.Sqrt(c.Dot(c))
		if la == 0 || lb == 0 || lc == 0 {
			return false, errors.New("touching shell boundaries have ambiguous containment")
		}
		sum += 2 * math.Atan2(a.Dot(b.Cross(c)), la*lb*lc+a.Dot(b)*lc+b.Dot(c)*la+c.Dot(a)*lb)
	}
	w := math.Abs(sum) / (4 * math.Pi)
	if math.Abs(w) < 1e-7 {
		return false, nil
	}
	if math.Abs(w-1) < 1e-7 {
		return true, nil
	}
	return false, errors.New("shell containment is ambiguous; no volume returned")
}

func selfIntersects(mesh []triangle) bool  { return intersectionSweep(mesh, mesh, true) }
func shellsIntersect(a, b []triangle) bool { return intersectionSweep(a, b, false) }

// triangleNode stores an exact union bound over one contiguous range of face indices.
// Leaves reference the original X-sorted faces, preserving each pair's predicate arguments.
type triangleNode struct {
	box         bounds
	begin, end  int
	left, right int
}

type triangleIndex struct {
	faces   []triangleBox
	indices []int
	nodes   []triangleNode
}

// triangleLeafSize bounds narrow-phase work after hierarchical bounds pruning.
const triangleLeafSize = 8

func intersectionSweep(a, b []triangle, same bool) bool {
	left := triangleBoxes(a)
	right := left
	if !same {
		right = triangleBoxes(b)
	}
	if len(left) == 0 || len(right) == 0 {
		return false
	}
	next, hit := intersectionPrefix(left, right, same)
	if hit || next == len(left) {
		return hit
	}
	index := newTriangleIndex(right)
	for i := next; i < len(left); i++ {
		start := 0
		if same {
			start = i + 1
		}
		if index.intersects(&left[i], start, 0, same) {
			return true
		}
	}
	return false
}

// intersectionPrefix finishes cheap/sparse sweeps without allocating a tree.
// The linear budget bounds repeated work before dense inputs switch to indexing;
// its returned face is retried in full, including the pair that exhausted the budget.
func intersectionPrefix(left, right []triangleBox, same bool) (int, bool) {
	budget := 4 * (len(left) + len(right))
	for i := range left {
		face := &left[i]
		start := 0
		if same {
			start = i + 1
		}
		for j := start; j < len(right); j++ {
			other := &right[j]
			if other.box.Min[0] > face.box.Max[0] {
				break
			}
			if budget == 0 {
				return i, false
			}
			budget--
			if !boxesTouch(face.box, other.box, 0) || same && shareVertex(face.triangle, other.triangle) {
				continue
			}
			if trianglesTouch(face.triangle, other.triangle) {
				return i, true
			}
		}
	}
	return len(left), false
}

// newTriangleIndex owns only bounds/index acceleration, never the source triangles.
func newTriangleIndex(faces []triangleBox) triangleIndex {
	index := triangleIndex{faces: faces, indices: make([]int, len(faces)), nodes: make([]triangleNode, 0, len(faces)/2+1)}
	for i := range index.indices {
		index.indices[i] = i
	}
	if len(faces) > 0 {
		index.build(0, len(faces))
	}
	return index
}

// build partitions only indices, never the source triangles. Every node bound
// contains all child face bounds, so pruning cannot exclude an overlapping pair.
func (index *triangleIndex) build(begin, end int) int {
	var box bounds
	for _, i := range index.indices[begin:end] {
		box.Add(index.faces[i].box.Min)
		box.Add(index.faces[i].box.Max)
	}
	node := len(index.nodes)
	index.nodes = append(index.nodes, triangleNode{box: box, begin: begin, end: end, left: -1, right: -1})
	if end-begin <= triangleLeafSize {
		return node
	}
	size := box.Size()
	axis := 0
	for i := 1; i < 3; i++ {
		if size[i] > size[axis] {
			axis = i
		}
	}
	// Partition spatially in one pass. Fall back to a sorted median only for
	// skewed/equal centers, keeping recursion balanced on adversarial inputs.
	pivot := box.Min[axis]/2 + box.Max[axis]/2
	mid := begin
	for i := begin; i < end; i++ {
		face := index.faces[index.indices[i]].box
		if face.Min[axis]/2+face.Max[axis]/2 < pivot {
			index.indices[mid], index.indices[i] = index.indices[i], index.indices[mid]
			mid++
		}
	}
	if min(mid-begin, end-mid) < (end-begin)/4 {
		slices.SortFunc(index.indices[begin:end], func(i, j int) int {
			a, b := index.faces[i].box, index.faces[j].box
			ca, cb := a.Min[axis]/2+a.Max[axis]/2, b.Min[axis]/2+b.Max[axis]/2
			if ca < cb {
				return -1
			}
			if ca > cb {
				return 1
			}
			return 0
		})
		mid = begin + (end-begin)/2
	}
	left, right := index.build(begin, mid), index.build(mid, end)
	index.nodes[node].left, index.nodes[node].right = left, right
	return node
}

// intersects retains the original inclusive bounds, adjacency and separating-axis
// checks. Self tests visit each unordered pair in its original argument order.
func (index *triangleIndex) intersects(face *triangleBox, start, node int, same bool) bool {
	current := &index.nodes[node]
	if !boxesTouch(face.box, current.box, 0) {
		return false
	}
	if current.left >= 0 {
		return index.intersects(face, start, current.left, same) || index.intersects(face, start, current.right, same)
	}
	for _, i := range index.indices[current.begin:current.end] {
		if i < start {
			continue
		}
		other := &index.faces[i]
		if !boxesTouch(face.box, other.box, 0) || same && shareVertex(face.triangle, other.triangle) {
			continue
		}
		if trianglesTouch(face.triangle, other.triangle) {
			return true
		}
	}
	return false
}
func triangleBoxes(mesh []triangle) []triangleBox {
	out := make([]triangleBox, len(mesh))
	for i, t := range mesh {
		out[i] = triangleBox{t, meshBounds([]triangle{t})}
	}
	slices.SortFunc(out, func(a, b triangleBox) int {
		if a.box.Min[0] < b.box.Min[0] {
			return -1
		}
		if a.box.Min[0] > b.box.Min[0] {
			return 1
		}
		return 0
	})
	return out
}
func shareVertex(a, b triangle) bool {
	for _, p := range a {
		for _, q := range b {
			if p == q {
				return true
			}
		}
	}
	return false
}
func trianglesTouch(a, b triangle) bool {
	ea := [3]vector{a[1].Sub(a[0]), a[2].Sub(a[1]), a[0].Sub(a[2])}
	eb := [3]vector{b[1].Sub(b[0]), b[2].Sub(b[1]), b[0].Sub(b[2])}
	na, nb := ea[0].Cross(ea[1]), eb[0].Cross(eb[1])
	// The separating-axis test always uses 17 axes. Keep them on the stack
	// rather than growing a slice for every candidate triangle pair.
	axes := [17]vector{na, nb}
	next := 2
	for _, u := range ea {
		for _, v := range eb {
			axes[next] = u.Cross(v)
			next++
		}
		axes[next] = na.Cross(u)
		next++
	}
	for _, v := range eb {
		axes[next] = nb.Cross(v)
		next++
	}
	for _, axis := range axes {
		length := math.Sqrt(axis.Dot(axis))
		if length == 0 {
			continue
		}
		axis = axis.Scale(1 / length)
		minA, maxA := math.Inf(1), math.Inf(-1)
		minB, maxB := math.Inf(1), math.Inf(-1)
		// Translate close to zero before projection to reduce cancellation.
		for _, p := range a {
			x := p.Sub(a[0]).Dot(axis)
			minA = min(minA, x)
			maxA = max(maxA, x)
		}
		for _, p := range b {
			x := p.Sub(a[0]).Dot(axis)
			minB = min(minB, x)
			maxB = max(maxB, x)
		}
		eps := 1e-12 * max(math.Abs(minA), math.Abs(maxA), math.Abs(minB), math.Abs(maxB), 1e-12)
		if maxA < minB-eps || maxB < minA-eps {
			return false
		}
	}
	return true
}
