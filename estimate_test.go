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
