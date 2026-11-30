package volume3d

import (
	"os"
	"strings"
	"testing"
)

func TestReversedDisconnectedOBJ(t *testing.T) {
	r, err := calculateFixture(testSource{File: "testdata/regression/audit/disjoint_reversed.obj", Unit: "mm"})
	if err != nil {
		t.Fatal(err)
	}
	assertNear(t, r.VolumeMM3, 9)
}

func TestNestedShellPositiveFilling(t *testing.T) {
	data, err := os.ReadFile("testdata/samples/cube_ascii.stl")
	if err != nil {
		t.Fatal(err)
	}
	outer, err := readSTL(data)
	if err != nil {
		t.Fatal(err)
	}
	inner := make([]triangle, len(outer))
	for i, face := range outer {
		for j, p := range face {
			inner[i][j] = p.Scale(0.5)
		}
	}
	// A same-orientation shell completely inside a filled solid adds no volume.
	mesh := append(append([]triangle(nil), outer...), inner...)
	v, err := meshVolume(mesh)
	if err != nil {
		t.Fatal(err)
	}
	assertNear(t, v, 8)
	// Reversing the whole cavity tree must still preserve a cavity.
	mesh = append(append([]triangle(nil), outer...), reverseMesh(inner)...)
	mesh = reverseMesh(mesh)
	v, err = meshVolume(mesh)
	if err != nil {
		t.Fatal(err)
	}
	assertNear(t, v, 7)
}

func TestRejectIntersectingShellsInSingleMesh(t *testing.T) {
	data, err := os.ReadFile("testdata/samples/cube_ascii.stl")
	if err != nil {
		t.Fatal(err)
	}
	first, err := readSTL(data)
	if err != nil {
		t.Fatal(err)
	}
	second := make([]triangle, len(first))
	for i, face := range first {
		for j, p := range face {
			second[i][j] = p.Add(vector{1, 1, 1})
		}
	}
	mesh := append(append([]triangle(nil), first...), second...)
	if _, err := meshVolume(mesh); err == nil || !strings.Contains(err.Error(), "intersecting or touching shells") {
		t.Fatalf("expected explicit repair rejection, got %v", err)
	}
}

func TestRejectSingularAndNonFinite3MFTransforms(t *testing.T) {
	for _, raw := range []string{"0 0 0 0 0 0 0 0 0 0 0 0", "NaN 0 0 0 1 0 0 0 1 0 0 0"} {
		if _, err := matrix3MF(raw, 1); err == nil {
			t.Fatalf("accepted invalid transform %q", raw)
		}
	}
}
