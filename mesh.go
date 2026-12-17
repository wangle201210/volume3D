package volume3d

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type vector [3]float64
type triangle [3]vector
type bounds struct {
	Min, Max vector
	Set      bool
}
type edge struct{ A, B int }
type edgeUse struct{ Count, Direction int }

func (v vector) Add(w vector) vector    { return vector{v[0] + w[0], v[1] + w[1], v[2] + w[2]} }
func (v vector) Sub(w vector) vector    { return vector{v[0] - w[0], v[1] - w[1], v[2] - w[2]} }
func (v vector) Scale(s float64) vector { return vector{v[0] * s, v[1] * s, v[2] * s} }
func (v vector) Dot(w vector) float64   { return v[0]*w[0] + v[1]*w[1] + v[2]*w[2] }
func (v vector) Cross(w vector) vector {
	return vector{v[1]*w[2] - v[2]*w[1], v[2]*w[0] - v[0]*w[2], v[0]*w[1] - v[1]*w[0]}
}
func (b *bounds) Add(v vector) {
	if !b.Set {
		b.Min, b.Max, b.Set = v, v, true
		return
	}
	for i := range 3 {
		b.Min[i] = min(b.Min[i], v[i])
		b.Max[i] = max(b.Max[i], v[i])
	}
}
func (b bounds) Size() vector { return b.Max.Sub(b.Min) }

// Integrate signed tetrahedra. A common reference near the mesh reduces
// cancellation for models located far from the global origin. The input must
// already encode outer shells and cavity shells with the correct relative winding.
func signedMeshVolume(mesh []triangle) (float64, error) {
	return integrateMesh(mesh, nil)
}

// fastSTLVolume admits only one edge-connected shell. Disconnected solids
// and cavities need the strict kernel's containment and union semantics.
func fastSTLVolume(mesh []triangle) (float64, vector, bool) {
	if len(mesh) < 4 {
		return 0, vector{}, false
	}
	parents := make([]int, len(mesh))
	sum, err := integrateMesh(mesh, parents)
	if err != nil || !isFinite(sum) || sum == 0 {
		return 0, vector{}, false
	}
	root := faceRoot(parents, 0)
	for i := 1; i < len(parents); i++ {
		if faceRoot(parents, i) != root {
			return 0, vector{}, false
		}
	}
	size := meshBounds(mesh).Size()
	box := size[0] * size[1] * size[2]
	volume := math.Abs(sum)
	if !isFinite(box) || box <= 0 || volume > box*(1+1e-12) || volume/1000 == 0 {
		return 0, vector{}, false
	}
	return volume, size, true
}

// integrateMesh also joins adjacent faces when parents is supplied. Store
// the signed first face index until the second use to reuse the edge map.
func integrateMesh(mesh []triangle, parents []int) (float64, error) {
	if len(mesh) == 0 {
		return 0, errors.New("no triangles")
	}
	// Cap the initial reservation for large inputs that may fail on the first face.
	hint := min(len(mesh), 500_000)
	vertices := make(map[vector]int, hint/2+2)
	edges := make(map[edge]edgeUse, 3*hint/2)
	ref := mesh[0][0]
	sum, correction := 0.0, 0.0
	for ti, t := range mesh {
		if parents != nil {
			parents[ti] = ti
		}
		var ids [3]int
		for i, p := range t {
			for _, x := range p {
				if math.IsNaN(x) || math.IsInf(x, 0) {
					return 0, errors.New("non-finite coordinate")
				}
			}
			id, ok := vertices[p]
			if !ok {
				id = len(vertices)
				vertices[p] = id
			}
			ids[i] = id
		}
		if t[1].Sub(t[0]).Cross(t[2].Sub(t[0])).Dot(t[1].Sub(t[0]).Cross(t[2].Sub(t[0]))) == 0 {
			return 0, fmt.Errorf("degenerate triangle %d", ti)
		}
		for i := range 3 {
			a, b := ids[i], ids[(i+1)%3]
			dir := 1
			if a > b {
				a, b = b, a
				dir = -1
			}
			e := edge{a, b}
			u := edges[e]
			if parents != nil {
				switch u.Count {
				case 0:
					u.Direction = (ti + 1) * dir
				case 1:
					other := -dir*u.Direction - 1
					if other < 0 {
						return 0, errors.New("inconsistent edge orientation")
					}
					parents[faceRoot(parents, ti)] = faceRoot(parents, other)
					u.Direction = 0
				default:
					return 0, errors.New("non-manifold edge")
				}
			} else {
				u.Direction += dir
			}
			u.Count++
			edges[e] = u
		}
		term := t[0].Sub(ref).Dot(t[1].Sub(ref).Cross(t[2].Sub(ref))) / 6
		y := term - correction
		next := sum + y
		correction = (next - sum) - y
		sum = next
	}
	bad, wrong := 0, 0
	for _, u := range edges {
		if u.Count != 2 {
			bad++
		}
		if u.Count == 2 && u.Direction != 0 {
			wrong++
		}
	}
	if bad != 0 || wrong != 0 {
		return 0, fmt.Errorf("mesh is not a consistently wound closed surface: %d boundary/non-manifold edges, %d winding conflicts", bad, wrong)
	}
	return sum, nil
}

func meshVolume(mesh []triangle) (float64, error) {
	v, err := unionMeshes([][]triangle{mesh}, true)
	return v, err
}

func readSTL(data []byte) ([]triangle, error) {
	if len(data) >= 84 {
		n := uint64(binary.LittleEndian.Uint32(data[80:84]))
		if 84+n*50 == uint64(len(data)) {
			mesh := make([]triangle, int(n))
			for i := range mesh {
				for j := range 3 {
					for k := range 3 {
						off := 84 + i*50 + 12 + j*12 + k*4
						mesh[i][j][k] = float64(math.Float32frombits(binary.LittleEndian.Uint32(data[off : off+4])))
					}
				}
			}
			return mesh, nil
		}
	}
	var mesh []triangle
	var verts []vector
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) > 0 && fields[0] == "vertex" {
			if len(fields) != 4 {
				return nil, errors.New("invalid ASCII STL vertex")
			}
			p, err := parseVec(fields[1:])
			if err != nil {
				return nil, err
			}
			verts = append(verts, p)
			if len(verts) == 3 {
				mesh = append(mesh, triangle{verts[0], verts[1], verts[2]})
				verts = verts[:0]
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(mesh) == 0 || len(verts) != 0 {
		return nil, errors.New("invalid or empty STL")
	}
	return mesh, nil
}

func parseVec(fields []string) (vector, error) {
	var v vector
	for i := range 3 {
		x, err := strconv.ParseFloat(fields[i], 64)
		if err != nil {
			return v, err
		}
		v[i] = x
	}
	return v, nil
}

func readOBJ(data []byte) ([]triangle, error) {
	var verts []vector
	var mesh []triangle
	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		line, _, _ := strings.Cut(scanner.Text(), "#")
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "v":
			if len(f) != 4 {
				return nil, errors.New("OBJ decoder accepts only XYZ vertex records")
			}
			v, err := parseVec(f[1:])
			if err != nil {
				return nil, err
			}
			verts = append(verts, v)
		case "f":
			if len(f) < 4 {
				return nil, errors.New("OBJ face needs at least three vertices")
			}
			poly := make([]vector, len(f)-1)
			for i, field := range f[1:] {
				value, _, _ := strings.Cut(field, "/")
				idx, err := strconv.Atoi(value)
				if err != nil {
					return nil, err
				}
				if idx < 0 {
					idx = len(verts) + idx
				} else {
					idx--
				}
				if idx < 0 || idx >= len(verts) {
					return nil, errors.New("OBJ vertex index out of range")
				}
				poly[i] = verts[idx]
			}
			// Fan triangulation is accepted only for convex planar faces.
			normal := poly[1].Sub(poly[0]).Cross(poly[2].Sub(poly[0]))
			for i, p := range poly {
				if math.Abs(p.Sub(poly[0]).Dot(normal)) > 1e-9*max(1, math.Sqrt(normal.Dot(normal))) {
					return nil, errors.New("non-planar OBJ polygon unsupported")
				}
				turn := poly[(i+1)%len(poly)].Sub(p).Cross(poly[(i+2)%len(poly)].Sub(poly[(i+1)%len(poly)]))
				if turn.Dot(normal) < 0 {
					return nil, errors.New("concave OBJ polygon needs a general triangulator")
				}
			}
			for i := 1; i < len(poly)-1; i++ {
				mesh = append(mesh, triangle{poly[0], poly[i], poly[i+1]})
			}
		case "curv", "surf":
			return nil, errors.New("free-form OBJ surfaces unsupported")
		}
	}
	return mesh, scanner.Err()
}
