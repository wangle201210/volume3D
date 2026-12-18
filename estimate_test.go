// Validate the opt-in estimator against analytical solids and unsafe openings.
package volume3d

import (
	"bytes"
	"errors"
	"math"
	"slices"
	"testing"
)

func TestEstimateSTL(t *testing.T) {
	cube := repairCube(t)
	other := slices.Clone(cube)
	for i := range other {
		for j := range other[i] {
			other[i][j][0] += .75
		}
	}
	overlap := append(slices.Clone(cube), other...)
	// Removing a cell makes a non-triangular opening, outside local repair.
	tinyHole := griddedCube(32, 0)[2:]
	cavity := slices.Clone(cube)
	for i := range cavity {
		for j := range cavity[i] {
			cavity[i][j] = cavity[i][j].Scale(.5)
		}
	}
	for _, tc := range []struct {
		name string
		mesh []triangle
		want float64
	}{
		{"overlap", overlap, 11},
		{"reversed", reverseMesh(overlap), 11},
		{"small opening", tinyHole, 8},
		{"cavity", append(slices.Clone(tinyHole), reverseMesh(cavity)...), 7},
		{"large opening", cube[1:], 0},
		{"open side", griddedCube(4, 0)[4:], 0},
		{"opposite shells", append(slices.Clone(cube), reverseMesh(other)...), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := repairSTL(tc.mesh)
			orig := bytes.Clone(data)
			opts := Options{Format: FormatSTL, Unit: UnitMillimeter, RepairSTL: true, EstimateSTL: true}
			if r, e := Calculate(data, opts); !errors.Is(e, ErrInvalidGeometry) || r.VolumeMM3 != 0 {
				t.Fatalf("strict accepted %+v %v", r, e)
			}
			opts.FastSTL = true
			r, e := Calculate(data, opts)
			if !bytes.Equal(data, orig) {
				t.Fatal("mutated source")
			}
			if tc.want == 0 {
				if !errors.Is(e, ErrInvalidGeometry) || r.VolumeMM3 != 0 {
					t.Fatalf("unsafe %+v %v", r, e)
				}
				return
			}
			if e != nil || r.Backend != BackendEstimatedVolume || r.Repaired || r.Triangles != len(tc.mesh) || math.Abs(r.VolumeMM3/tc.want-1) > .01 {
				t.Fatalf("estimate %+v %v", r, e)
			}
		})
	}
}

func TestEstimateLimit(t *testing.T) {
	if !consistentEstimate(100, 101) || consistentEstimate(100, 101.001) || consistentEstimate(0, 0) || consistentEstimate(1, math.NaN()) {
		t.Fatal("incorrect one-percent gate")
	}
}

// TestFastSTLOrder distinguishes early estimates from the two fallback paths.
func TestFastSTLOrder(t *testing.T) {
	cube := repairCube(t)
	inner := slices.Clone(cube)
	for i, t := range inner {
		for j, p := range t {
			inner[i][j] = p.Scale(.5)
		}
	}
	cavity := append(slices.Clone(cube), reverseMesh(inner)...)
	for i, t := range inner {
		for j, p := range t {
			inner[i][j] = p.Add(vector{3, 0, 0})
		}
	}
	disjoint := append(slices.Clone(cube), reverseMesh(inner)...)
	duplicate := append(slices.Clone(cube), cube[0])
	for _, tc := range []struct {
		name     string
		mesh     []triangle
		strict   bool
		backend  Backend
		repaired bool
		volume   float64
	}{
		{"fast", cube, false, BackendSignedVolume, false, 8},
		{"estimate before strict", cavity, false, BackendEstimatedVolume, false, 7},
		{"strict skips estimate", cavity, true, BackendManifold, false, 7},
		{"reversed component needs strict", disjoint, false, BackendManifold, false, 9},
		{"duplicate needs repair", duplicate, false, BackendManifold, true, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := repairSTL(tc.mesh)
			before := bytes.Clone(src)
			r, err := Calculate(src, Options{Format: FormatSTL, Unit: UnitMillimeter, FastSTL: !tc.strict, EstimateSTL: true, RepairSTL: true})
			if err != nil || r.Backend != tc.backend || r.Repaired != tc.repaired || !bytes.Equal(before, src) {
				t.Fatalf("unexpected path: %+v %v", r, err)
			}
			assertNear(t, r.VolumeMM3, tc.volume)
		})
	}
}
