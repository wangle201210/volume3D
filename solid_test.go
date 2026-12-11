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

// TestTriangleContactDoesNotAllocate preserves the allocation budget of the
// hot narrow-phase check for separated, touching, crossing and coplanar faces.
func TestTriangleContactDoesNotAllocate(t *testing.T) {
	a := triangle{{0, 0, 0}, {2, 0, 0}, {0, 2, 0}}
	for _, tc := range []struct {
		name string
		b    triangle
		want bool
	}{
		{"separated", triangle{{0, 0, 3}, {2, 0, 3}, {0, 2, 3}}, false},
		{"touching", triangle{{1, 0, 0}, {1, -1, 1}, {1, -1, -1}}, true},
		{"crossing", triangle{{0.5, 0.5, -1}, {0.5, 0.5, 1}, {1, 0.5, 0}}, true},
		{"coplanar", triangle{{0.2, 0.2, 0}, {0.4, 0.2, 0}, {0.2, 0.4, 0}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := trianglesTouch(a, tc.b); got != tc.want {
				t.Fatalf("contact=%v, want %v", got, tc.want)
			}
			if allocations := testing.AllocsPerRun(100, func() { trianglesTouch(a, tc.b) }); allocations != 0 {
				t.Fatalf("contact check allocated %g times", allocations)
			}
		})
	}
}

// TestHierarchyMatchesAllPairs exercises deep trees, equal centers and a long
// face spanning otherwise disjoint groups; a single late contact cannot hide behind an earlier match.
func TestHierarchyMatchesAllPairs(t *testing.T) {
	for _, count := range []int{0, 1, 7, 8, 9, 31, 32, 33, 97} {
		for _, contact := range []bool{false, true} {
			t.Run(fmt.Sprintf("faces-%d/contact-%v", count, contact), func(t *testing.T) {
				left := []triangle{{{0, 0, 0}, {300, 0, 0}, {0, 2, 0}}}
				right := make([]triangle, count)
				for i := range right {
					x, y, z := float64(i), float64(100+i), float64(i%3)
					right[i] = triangle{{x, y, z}, {x + 1, y, z}, {x, y + 1, z}}
				}
				if contact && count > 0 {
					right[count-1] = triangle{{96, 0.5, -1}, {96, 0.5, 1}, {97, 0.5, 0}}
				}
				before := slices.Clone(right)
				if got, want := shellsIntersect(left, right), allPairsTouch(left, right, false); got != want {
					t.Fatalf("cross-mesh check=%v, want %v", got, want)
				}
				if !slices.Equal(before, right) {
					t.Fatal("hierarchy changed input triangles")
				}
				if len(right) > 0 {
					index := newTriangleIndex(triangleBoxes(right))
					face := triangleBoxes(left)[0]
					if got, want := index.intersects(&face, 0, 0, false), allPairsTouch(left, right, false); got != want {
						t.Fatalf("forced hierarchy check=%v, want %v", got, want)
					}
				}
				mesh := append(slices.Clone(left), right...)
				if got, want := selfIntersects(mesh), allPairsTouch(mesh, mesh, true); got != want {
					t.Fatalf("self check=%v, want %v", got, want)
				}
			})
		}
	}
	mesh := make([]triangle, 65)
	for i := range mesh {
		// Identical boxes and centroids must still form bounded-depth halves.
		mesh[i] = triangle{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}}
	}
	if selfIntersects(mesh) != allPairsTouch(mesh, mesh, true) {
		t.Fatal("equal-center hierarchy differs from adjacency-aware all-pairs check")
	}
}

// TestPrefixBudgetRetainsCurrentFace places the only hit at or after the
// dense-prefix budget, so indexing must retry rather than skip that outer face.
func TestPrefixBudgetRetainsCurrentFace(t *testing.T) {
	for _, size := range []int{16, 65, 129} {
		for _, hitFace := range []int{8, size - 1} {
			left := make([]triangle, size)
			right := make([]triangle, size)
			for i := range left {
				x, y := float64(i)*0.01, float64(i*4)
				left[i] = triangle{{x, y, 0}, {x + 100, y, 0}, {x, y + 1, 0}}
				right[i] = triangle{{x, y + 2, 0}, {x + 100, y + 2, 0}, {x, y + 3, 0}}
			}
			// Eight complete scans exhaust the budget. The only hit is either on
			// the yielding face itself or on the last face reached after indexing.
			right[size-1] = left[hitFace]
			boxesA, boxesB := triangleBoxes(left), triangleBoxes(right)
			next, hit := intersectionPrefix(boxesA, boxesB, false)
			if hit || next != 8 {
				t.Fatalf("dense prefix did not yield on face 8: next=%d hit=%v", next, hit)
			}
			if !shellsIntersect(left, right) || !allPairsTouch(left, right, false) {
				t.Fatal("dense continuation lost the last-face contact")
			}
		}
	}
}

// TestHierarchyBalancesSkewedCenters checks the sorting fallback and exact leaf
// coverage when one distant face makes midpoint partitioning unbalanced.
func TestHierarchyBalancesSkewedCenters(t *testing.T) {
	mesh := make([]triangle, 1025)
	for i := range mesh {
		x := float64(i%4) * 0.01
		mesh[i] = triangle{{x, 0, 0}, {x + 1, 0, 0}, {x, 1, 0}}
	}
	mesh[len(mesh)-1] = triangle{{1e6, 0, 0}, {1e6 + 1, 0, 0}, {1e6, 1, 0}}
	index := newTriangleIndex(triangleBoxes(mesh))
	seen := make(map[int]bool)
	var inspect func(int, int)
	inspect = func(node, depth int) {
		if depth > 32 {
			t.Fatal("unbalanced hierarchy")
		}
		current := index.nodes[node]
		if current.left >= 0 {
			if !boundsContains(current.box, index.nodes[current.left].box) || !boundsContains(current.box, index.nodes[current.right].box) {
				t.Fatal("parent does not enclose both children")
			}
			inspect(current.left, depth+1)
			inspect(current.right, depth+1)
			return
		}
		for _, i := range index.indices[current.begin:current.end] {
			if seen[i] || !boundsContains(current.box, index.faces[i].box) {
				t.Fatal("duplicate or unenclosed leaf face")
			}
			seen[i] = true
		}
	}
	inspect(0, 0)
	if len(seen) != len(mesh) {
		t.Fatal("hierarchy lost a face")
	}
}
