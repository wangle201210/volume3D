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
