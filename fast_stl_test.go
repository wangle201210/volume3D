// Exercise fast measurement and strict fallback with synthetic STL shells.
package volume3d

import (
	"bytes"
	"errors"
	"slices"
	"testing"
)

// TestFastSTL verifies the fast path, independent strict default and private repair.
func TestFastSTL(t *testing.T) {
	cube := repairCube(t)
	inner := slices.Clone(cube)
	for i := range inner {
		for j, p := range inner[i] {
			inner[i][j] = p.Scale(.5)
		}
	}
	wrong := slices.Clone(cube)
	wrong[0][0], wrong[0][1] = wrong[0][1], wrong[0][0]
	folded := griddedCube(16, .126)
	for _, tc := range []struct {
		name     string
		mesh     []triangle
		backend  Backend
		volume   float64
		repaired bool
	}{
		{"single", cube, BackendSignedVolume, 8, false},
		{"reversed", reverseMesh(cube), BackendSignedVolume, 8, false},
		{"folded", folded, BackendSignedVolume, 8, false},
		{"nested", append(slices.Clone(cube), inner...), BackendManifold, 8, false},
		{"cavity", append(slices.Clone(cube), reverseMesh(inner)...), BackendManifold, 7, false},
		{"duplicate", append(slices.Clone(cube), cube[0]), BackendManifold, 8, true},
		{"open", cube[1:], "", 0, false},
		{"wrong winding", wrong, "", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := repairSTL(tc.mesh)
			orig := bytes.Clone(src)
			opt := Options{Format: FormatSTL, Unit: UnitMillimeter, FastSTL: true, RepairSTL: true}
			r, err := Calculate(src, opt)
			if !bytes.Equal(orig, src) {
				t.Fatal("modified input")
			}
			if tc.volume == 0 {
				if !errors.Is(err, ErrInvalidGeometry) || r.VolumeMM3 != 0 {
					t.Fatalf("unsafe source: %+v %v", r, err)
				}
				return
			}
			if err != nil || r.Backend != tc.backend || r.Repaired != tc.repaired || r.Triangles != len(tc.mesh) || r.DimensionsMM != [3]float64{2, 2, 2} {
				t.Fatalf("%+v %v", r, err)
			}
			assertNear(t, r.VolumeMM3, tc.volume)
		})
	}
	if _, err := Calculate(repairSTL(folded), Options{Format: FormatSTL, Unit: UnitMillimeter}); !errors.Is(err, ErrInvalidGeometry) {
		t.Fatal("SDK strict default changed", err)
	}
}
