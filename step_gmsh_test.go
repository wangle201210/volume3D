package volume3d

import (
	"math"
	"strings"
	"testing"
)

func TestDownloadedCADVolumes(t *testing.T) {
	cases := []struct {
		file   string
		want   float64
		solids int
	}{
		{"testdata/samples/red_cube_blue_cylinder.step", 10*10*10 + math.Pi*5*5*10, 2},
		{"testdata/samples/named_faces.stp", 100 * 100 * 100, 1},
		{"testdata/samples/torus.stp", 2 * math.Pi * math.Pi * 1 * 0.2 * 0.2, 1},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			r, err := calculateFixture(testSource{File: tc.file})
			if err != nil {
				t.Fatal(err)
			}
			assertNear(t, r.VolumeMM3, tc.want)
			if r.Solids != tc.solids {
				t.Fatalf("got %d solids, want %d", r.Solids, tc.solids)
			}
			t.Logf("Go+cgo CAD volume %.12g mm³; analytic reference %.12g mm³", r.VolumeMM3, tc.want)
		})
	}
}

func TestRejectDownloadedDisconnectedCAD(t *testing.T) {
	_, err := calculateFixture(testSource{File: "testdata/samples/cube.step"})
	if err == nil || !strings.Contains(err.Error(), "no CAD volume entities") {
		t.Fatalf("expected invalid CAD rejection, got %v", err)
	}
}

// TestCADMixedBooleanContacts preserves analytic union geometry when source
// solids overlap, coincide, contain another solid or touch at faces/edges.
// Generated with Gmsh 4.15.2: two overlapping 2mm cubes contribute 15mm³;
// coincident/contained cubes contribute 8mm³; face- and edge-touching groups
// contribute 16mm³ each. The overall extents are 34x4x3mm and five solids remain.
func TestCADMixedBooleanContacts(t *testing.T) {
	r, err := calculateFixture(testSource{File: "testdata/regression/fixtures/mixed_boolean_solids.step"})
	if err != nil {
		t.Fatal(err)
	}
	assertNear(t, r.VolumeMM3, 55)
	if r.Solids != 5 {
		t.Fatalf("got %d solids, want 5", r.Solids)
	}
	for axis, want := range []float64{34, 4, 3} {
		if math.Abs(r.DimensionsMM[axis]-want) > 1e-6 {
			t.Fatalf("dimensions=%v, expected 34x4x3mm within CAD bounds tolerance", r.DimensionsMM)
		}
	}
}
