package volume3d

import (
	"archive/zip"
	"encoding/json"
	"encoding/xml"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDownloadedMeshVolumes(t *testing.T) {
	cases := []struct {
		file, unit string
		want       float64
	}{
		{"cube_binary.stl", "mm", 20 * 20 * 20},
		{"cube_ascii.stl", "mm", 2 * 2 * 2},
		{"tetrahedron.stl", "mm", 1.0 / 6},
		{"box.obj", "mm", 1},
		{"box.3mf", "file", 10 * 20 * 30},
		{"box_prod.3mf", "file", 10 * 20 * 30},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			r, err := calculateFixture(testSource{File: filepath.Join("testdata", "samples", tc.file), Unit: tc.unit})
			if err != nil {
				t.Fatal(err)
			}
			assertNear(t, r.VolumeMM3, tc.want)
			t.Logf("Go volume %.12g mm³; analytic reference %.12g mm³", r.VolumeMM3, tc.want)
		})
	}
}

func TestRejectInward3MFFixture(t *testing.T) {
	_, err := calculateFixture(testSource{File: "testdata/samples/cube_grid.3mf"})
	if err == nil || !strings.Contains(err.Error(), "inward normals") {
		t.Fatalf("expected inward 3MF rejection, got %v", err)
	}
}

func TestSphereMeshApproximation(t *testing.T) {
	r, err := calculateFixture(testSource{File: "testdata/samples/sphere.3mf"})
	if err != nil {
		t.Fatal(err)
	}
	analytic := 4.0 / 3 * math.Pi * math.Pow(10, 3)
	difference := 1 - r.VolumeMM3/analytic
	if difference <= 0 || difference > 0.005 {
		t.Fatalf("sphere mesh error %.6f%%", difference*100)
	}
	t.Logf("mesh=%.12f mm³; ideal radius-10 sphere=%.12f mm³; tessellation difference=%.6f%%", r.VolumeMM3, analytic, 100*difference)
}

func TestDownloadedHashes(t *testing.T) {
	data, err := os.ReadFile("testdata/sources.json")
	if err != nil {
		t.Fatal(err)
	}
	var sources []testSource
	if err := json.Unmarshal(data, &sources); err != nil {
		t.Fatal(err)
	}
	for _, source := range sources {
		// calculate verifies the SHA before dispatching a backend; native backend
		// availability and expected geometry failures are tested separately.
		r, err := calculateFixture(source)
		if r.SHA256 != source.SHA256 {
			t.Fatalf("%s: hash mismatch (%v)", source.File, err)
		}
	}
}

func TestRejectOpenSurfaceAndMissingUnits(t *testing.T) {
	_, err := calculateFixture(testSource{File: "testdata/samples/cube_missing_corner.stl", Unit: "mm"})
	if err == nil || !strings.Contains(err.Error(), "closed surface") {
		t.Fatalf("expected open surface rejection, got %v", err)
	}
	for _, file := range []string{"testdata/samples/box.obj", "testdata/samples/cube_binary.stl"} {
		if _, err := calculateFixture(testSource{File: file}); err == nil {
			t.Fatalf("accepted %s without units", file)
		}
	}
	r, err := calculateFixture(testSource{File: "testdata/samples/box.obj", Unit: "cm"})
	if err != nil {
		t.Fatal(err)
	}
	assertNear(t, r.VolumeMM3, 1000)
}

func TestTranslationReversedWindingAndCavity(t *testing.T) {
	data, err := os.ReadFile("testdata/samples/cube_ascii.stl")
	if err != nil {
		t.Fatal(err)
	}
	mesh, err := readSTL(data)
	if err != nil {
		t.Fatal(err)
	}
	translated := make([]triangle, len(mesh))
	withCavity := append([]triangle(nil), mesh...)
	for i, face := range mesh {
		for j, p := range face {
			translated[i][j] = p.Add(vector{1e6, -2e6, 3e6})
		}
		inner := triangle{face[2].Scale(0.5), face[1].Scale(0.5), face[0].Scale(0.5)}
		withCavity = append(withCavity, inner)
	}
	v, err := meshVolume(translated)
	if err != nil {
		t.Fatal(err)
	}
	assertNear(t, v, 8)
	for i := range translated {
		translated[i][1], translated[i][2] = translated[i][2], translated[i][1]
	}
	v, err = meshVolume(translated)
	if err != nil {
		t.Fatal(err)
	}
	assertNear(t, v, 8)
	v, err = meshVolume(withCavity)
	if err != nil {
		t.Fatal(err)
	}
	assertNear(t, v, 8-1)
}

func Test3MFBuildInstancesUnitsAndTransforms(t *testing.T) {
	z, err := zip.OpenReader("testdata/samples/box.3mf")
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	target := filepath.Join(t.TempDir(), "transformed.3mf")
	f, err := os.Create(target)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for _, part := range z.File {
		if part.Name != "3D/3dmodel.model" {
			if err := w.Copy(part); err != nil {
				t.Fatal(err)
			}
			continue
		}
		r, err := part.Open()
		if err != nil {
			t.Fatal(err)
		}
		var model model3MF
		err = xml.NewDecoder(r).Decode(&model)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		// Rewrite only the unit and build items; the mesh comes from the downloaded sample.
		model.Unit = "inch"
		model.Items = []item3MF{
			{ObjectID: 1, Transform: "2 0 0 0 3 0 0 0 4 1000 2000 3000"},
			{ObjectID: 1, Transform: "1 0 0 0 1 0 0 0 1 -1000 -2000 -3000"},
			{ObjectID: 1, Printable: "false"},
		}
		out, err := w.Create(part.Name)
		if err != nil {
			t.Fatal(err)
		}
		if err := xml.NewEncoder(out).Encode(model); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := calculateFixture(testSource{File: target})
	if err != nil {
		t.Fatal(err)
	}
	assertNear(t, r.VolumeMM3, 6000*(2*3*4+1)*math.Pow(25.4, 3))
	if r.Instances != 2 {
		t.Fatalf("got %d instances", r.Instances)
	}
}

func assertNear(t *testing.T, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9*max(1, math.Abs(want)) {
		t.Fatalf("got %.15g, want %.15g", got, want)
	}
}
