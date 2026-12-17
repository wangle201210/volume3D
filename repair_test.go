package volume3d

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"testing"
)

// Test the inclusive limit without allocating a million-face mesh in every CI run.
func TestSTLRepairFaceBudget(t *testing.T) {
	for _, n := range []int{3, 4, 500_001, 999_999, 1_000_000, 1_000_001} {
		if withinRepairBudget(n) != (n >= 4 && n <= 1_000_000) {
			t.Errorf("unexpected STL repair eligibility for %d faces", n)
		}
	}
}

// Use only generated geometry and the existing public samples.
func repairCube(t *testing.T) []triangle {
	t.Helper()
	data, err := os.ReadFile("testdata/samples/cube_ascii.stl")
	if err != nil {
		t.Fatal(err)
	}
	mesh, err := readSTL(data)
	if err != nil {
		t.Fatal(err)
	}
	return mesh
}

func repairSTL(mesh []triangle) []byte {
	buf := make([]byte, 84+50*len(mesh))
	binary.LittleEndian.PutUint32(buf[80:], uint32(len(mesh)))
	for i, t := range mesh {
		for j, p := range t {
			for k, v := range p {
				binary.LittleEndian.PutUint32(buf[96+50*i+12*j+4*k:], math.Float32bits(float32(v)))
			}
		}
	}
	return buf
}

func checkRepair(t *testing.T, mesh []triangle, want float64) {
	t.Helper()
	data := repairSTL(mesh)
	src := bytes.Clone(data)
	hash := sha256.Sum256(data)
	opt := Options{Format: FormatSTL, Unit: UnitMillimeter, ExpectedSHA256: hex.EncodeToString(hash[:])}
	if r, err := Calculate(data, opt); !errors.Is(err, ErrInvalidGeometry) || r.Repaired {
		t.Fatalf("strict path: %+v %v", r, err)
	}
	opt.RepairSTL = true
	res, err := Calculate(data, opt)
	if !bytes.Equal(data, src) || res.SHA256 != opt.ExpectedSHA256 {
		t.Fatal("source bytes or hash changed")
	}
	if want == 0 {
		if !errors.Is(err, ErrInvalidGeometry) || res.Repaired || res.VolumeMM3 != 0 || res.DimensionsMM != [3]float64{} {
			t.Fatalf("unsafe geometry accepted: %+v %v", res, err)
		}
		return
	}
	if err != nil || !res.Repaired || res.Backend != BackendManifold || res.Triangles != len(mesh) || res.DimensionsMM != [3]float64{2, 2, 2} {
		t.Fatalf("repair: %+v %v", res, err)
	}
	assertNear(t, res.VolumeMM3, want)
	again, err := CalculateReader(bytes.NewReader(data), opt)
	if err != nil || !reflect.DeepEqual(again, res) {
		t.Fatalf("unstable replay: %+v %v", again, err)
	}
}

func TestSTLRepairIsOptInAndPreservesMeasurements(t *testing.T) {
	for _, name := range []string{"cube_ascii.stl", "cube_binary.stl", "tetrahedron.stl", "box.obj", "box.3mf"} {
		opts := Options{Unit: UnitMillimeter}
		a, err := CalculateFile("testdata/samples/"+name, opts)
		if err != nil {
			t.Fatal(err)
		}
		opts.RepairSTL = true
		b, err := CalculateFile("testdata/samples/"+name, opts)
		if err != nil || b.Repaired || !reflect.DeepEqual(a, b) {
			t.Fatalf("unexpected changes for %s: %+v %v", name, b, err)
		}
	}
	cube := repairCube(t)
	a, b, c := cube[0][0], cube[0][1], cube[0][2]
	checkRepair(t, append(slices.Clone(cube), triangle{b, c, a}), 8)
	checkRepair(t, append(slices.Clone(cube), triangle{a, a, b}), 8)
	// Subdivide an edge on one side and add its collinear bridging face.
	p := a.Add(b).Scale(.5)
	checkRepair(t, append(slices.Clone(cube[1:]), triangle{a, p, c}, triangle{p, b, c}, triangle{a, b, p}), 8)
	checkRepair(t, reverseMesh(append(slices.Clone(cube), cube[0])), 8)
}

// An annulus around a scaled copy of a cube triangle models a missing patch.
func openCube(t *testing.T, scale float64) []triangle {
	cube := repairCube(t)
	f := cube[0]
	o := f[0].Add(f[1]).Add(f[2]).Scale(1.0 / 3)
	var inner triangle
	for i, p := range f {
		inner[i] = o.Add(p.Sub(o).Scale(scale))
	}
	faces := cube[1:]
	for i, p := range f {
		j := (i + 1) % 3
		faces = append(faces, triangle{p, f[j], inner[j]}, triangle{p, inner[j], inner[i]})
	}
	return faces
}

func TestSTLRepairRejectsAmbiguousChanges(t *testing.T) {
	checkRepair(t, openCube(t, .002), 8)
	checkRepair(t, openCube(t, .2), 0)
	cube := repairCube(t)
	checkRepair(t, cube[1:], 0)
	checkRepair(t, append(slices.Clone(cube), triangle{cube[0][1], cube[0][0], cube[0][2]}), 0)
	checkRepair(t, append(slices.Clone(cube), triangle{{0, 0, 0}, {.001, 0, 0}, {0, .001, 0}}), 0)
	checkRepair(t, append(slices.Clone(cube), triangle{{math.NaN(), 0, 0}, {}, {}}), 0)
	b := slices.Clone(cube)
	for i := range b {
		for k := range b[i] {
			b[i][k] = b[i][k].Add(vector{1, 1, 1})
		}
	}
	checkRepair(t, append(cube, b...), 0)
}

// A local fold in one planar face has no effect on cube extents or true volume.
func griddedCube(div int, fold float64) []triangle {
	var faces []triangle
	for axis := range 3 {
		for _, side := range []float64{1, -1} {
			point := func(i, j int) vector {
				var p vector
				p[axis] = side
				p[(axis+1)%3] = 2*float64(i)/float64(div) - 1
				p[(axis+2)%3] = 2*float64(j)/float64(div) - 1
				if axis == 2 && side == 1 && i == div/2 && j == i {
					p[0] += fold
				}
				return p
			}
			for i := range div {
				for j := range div {
					a, b, c, d := point(i, j), point(i+1, j), point(i+1, j+1), point(i, j+1)
					if side < 0 {
						b, d = d, b
					}
					faces = append(faces, triangle{a, b, c}, triangle{c, d, a})
				}
			}
		}
	}
	return faces
}

func TestSTLRepairLocalIntersections(t *testing.T) {
	checkRepair(t, griddedCube(16, .126), 8)
	checkRepair(t, griddedCube(16, .25), 0)
}

func TestSTLRepairNonManifoldBoundaries(t *testing.T) {
	// Extra flap at a short edge of an otherwise closed cube.
	base := griddedCube(32, 0)
	a, b := base[0][0], base[0][1]
	inside := a.Add(b).Scale(.5)
	inside[0], inside[2] = .999, -.999
	checkRepair(t, append(slices.Clone(base), triangle{a, b, inside}), 8)
	// Same boundary but a protrusion far into the interior must not be pruned.
	checkRepair(t, append(slices.Clone(base), triangle{a, b, {0, 0, 0}}), 0)
	// A closed cavity and a broken outer shell must never yield a filled cube.
	inner := reverseMesh(repairCube(t))
	for i := range inner {
		for j := range inner[i] {
			inner[i][j] = inner[i][j].Scale(.001)
		}
	}
	checkRepair(t, append(append(base, base[0]), inner...), 0)
}

func BenchmarkSTLRepair(b *testing.B) {
	for _, fold := range []float64{0, .016} {
		src := repairSTL(griddedCube(128, fold))
		for _, enabled := range []bool{false, true} {
			b.Run(fmt.Sprintf("fold=%g/enabled=%t", fold, enabled), func(b *testing.B) {
				opt := Options{Format: FormatSTL, Unit: UnitMillimeter, RepairSTL: enabled}
				b.ReportAllocs()
				for b.Loop() {
					res, err := Calculate(src, opt)
					if (err == nil) != (enabled || fold == 0) || res.Repaired != (enabled && fold != 0) {
						b.Fatalf("%+v %v", res, err)
					}
				}
			})
		}
	}
}

// A vertex just inside the diagonal of the top face creates an inverted
// sliver. The point belongs to the other side of that diagonal in the fan.
func TestRepairCoplanarSliver(t *testing.T) {
	cube := repairCube(t)
	a, b, c, d := cube[8][0], cube[8][1], cube[8][2], cube[9][1]
	p := vector{0, 0.0001, 1}
	// Triangulate the lower half using p, leaving the upper triangle whole.
	// Split the lower fan once so its contact is between non-adjacent faces.
	q, r := vector{0, -.5, 1}, vector{.5, -.4, 1}
	mesh := append(slices.Clone(cube[:8]), cube[10:]...)
	mesh = append(mesh, triangle{a, b, c}, triangle{b, a, p},
		triangle{a, d, q}, triangle{d, b, r}, triangle{d, r, q},
		triangle{b, p, r}, triangle{p, q, r}, triangle{p, a, q})
	checkRepair(t, mesh, 8)
	checkRepair(t, reverseMesh(mesh), 8)

	// Do not flatten a non-planar contact or a larger fold.
	for _, tip := range []vector{{0, 0.0001, 0.9999}, {0, 0.01, 1}} {
		bad := slices.Clone(mesh)
		for i := range bad {
			for j, v := range bad[i] {
				if v == p {
					bad[i][j] = tip
				}
			}
		}
		m := indexRepairMesh(bad)
		if m.flipSliver(m.seams()) {
			t.Fatalf("unsafe diagonal replacement at %v", tip)
		}
	}
	// A second, independent defect must still fail strict validation.
	both := slices.Clone(mesh)
	for i, t := range mesh[10:] {
		for k, v := range t {
			t[k][2] = -v[2]
		}
		t[0], t[1] = t[1], t[0]
		if i < 2 {
			both[8+i] = t
		} else {
			both = append(both, t)
		}
	}
	checkRepair(t, both, 0)
}
