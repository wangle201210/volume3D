package volume3d

import "testing"

func TestOverlapping3MFUnion(t *testing.T) {
	for _, file := range []string{"testdata/regression/audit/overlap_components.3mf", "testdata/regression/audit/overlap_items.3mf"} {
		t.Run(file, func(t *testing.T) {
			r, err := calculateFixture(testSource{File: file})
			if err != nil {
				t.Fatal(err)
			}
			assertNear(t, r.VolumeMM3, 15)
		})
	}
}

func TestBooleanGeometryRegressionFixtures(t *testing.T) {
	cases := []struct {
		file string
		want float64
	}{
		{"testdata/regression/fixtures/identical_components.3mf", 8},
		{"testdata/regression/fixtures/contained_items.3mf", 8},
		{"testdata/regression/fixtures/cavity_island_components.3mf", 7.125},
		{"testdata/regression/fixtures/mirrored_items.3mf", 8},
		{"testdata/regression/fixtures/inch.3mf", 8 * 25.4 * 25.4 * 25.4},
		{"testdata/regression/fixtures/overlap.step", 15},
		{"testdata/regression/fixtures/overlap.stp", 15},
		{"testdata/regression/fixtures/cavity.step", 7},
		{"testdata/regression/fixtures/cavity.stp", 7},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			r, err := calculateFixture(testSource{File: tc.file})
			if err != nil {
				t.Fatal(err)
			}
			assertNear(t, r.VolumeMM3, tc.want)
		})
	}
}
