package volume3d

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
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

// TestIntersectionSweepMatchesAllPairs covers adjacency, equal sweep coordinates,
// inclusive boundary contact and varied input orders without using the sweep as its oracle.
func TestIntersectionSweepMatchesAllPairs(t *testing.T) {
	flat := triangle{{0, 0, 0}, {2, 0, 0}, {0, 2, 0}}
	cases := []struct {
		name string
		a, b []triangle
	}{
		{"empty", nil, nil},
		{"single", []triangle{flat}, nil},
		{"crossing", []triangle{flat, {{0.5, 0.5, -1}, {0.5, 0.5, 1}, {1, 0.5, 0}}}, nil},
		{"adjacent", []triangle{flat, {{0, 0, 0}, {0, 0, 2}, {2, 0, 0}}}, nil},
		{"boundary-contact", []triangle{flat}, []triangle{{{1, 0, 0}, {1, -1, 1}, {1, -1, -1}}}},
		{"equal-minimum", []triangle{flat, {{0, 0.5, -1}, {0, 0.5, 1}, {1, 0.5, 0}}}, nil},
		{"disjoint-equal-minimum", []triangle{flat, {{0, 0, 3}, {2, 0, 3}, {0, 2, 3}}}, nil},
	}
	random := rand.New(rand.NewPCG(4, 17))
	for sample := range 100 {
		a, b := make([]triangle, 12), make([]triangle, 9)
		for _, mesh := range [][]triangle{a, b} {
			for i := range mesh {
				x := float64(random.IntN(8))
				y, z := random.Float64()*8, random.Float64()*8
				mesh[i] = triangle{{x, y, z}, {x, y + 1, z}, {x + 1, y, z + 1}}
			}
		}
		cases = append(cases, struct {
			name string
			a, b []triangle
		}{fmt.Sprintf("generated-%d", sample), a, b})
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reordered := slices.Clone(tc.a)
			slices.Reverse(reordered)
			for _, a := range [][]triangle{tc.a, reverseMesh(tc.a), reordered} {
				if got, want := selfIntersects(a), allPairsTouch(a, a, true); got != want {
					t.Fatalf("self intersection: got %v, want %v", got, want)
				}
				if got, want := shellsIntersect(a, tc.b), allPairsTouch(a, tc.b, false); got != want {
					t.Fatalf("shell intersection: got %v, want %v", got, want)
				}
			}
		})
	}
}

// allPairsTouch is deliberately unsorted and quadratic, retaining the exact geometry
// predicates so the test isolates broad-phase pair selection from numerical semantics.
func allPairsTouch(a, b []triangle, same bool) bool {
	for i, x := range a {
		for j, y := range b {
			if same && (j <= i || shareVertex(x, y)) {
				continue
			}
			if boxesTouch(meshBounds([]triangle{x}), meshBounds([]triangle{y}), 0) && trianglesTouch(x, y) {
				return true
			}
		}
	}
	return false
}

// BenchmarkSelfIntersectionSeparatedFaces exposes accidental prefix rescans using
// separated faces whose sweep has no candidate intersections, without private fixtures.
func BenchmarkSelfIntersectionSeparatedFaces(b *testing.B) {
	for _, faces := range []int{1_000, 10_000} {
		b.Run(fmt.Sprintf("%d", faces), func(b *testing.B) {
			mesh := make([]triangle, faces)
			for i := range mesh {
				x := float64(i * 2)
				mesh[i] = triangle{{x, 0, 0}, {x + 1, 0, 0}, {x, 1, 0}}
			}
			b.ReportAllocs()
			for b.Loop() {
				if selfIntersects(mesh) {
					b.Fatal("separated faces intersect")
				}
			}
		})
	}
}
