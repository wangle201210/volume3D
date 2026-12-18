// Cross-check the oriented volume of imperfect STL input against independent
// winding ray integrals. Never change the original triangles or claim closure.
package volume3d

import (
	"cmp"
	"math"
	"slices"
)

type crossing struct {
	depth float64
	delta int
}

// Two relatively prime grid sizes reduce aliasing on periodic features.
const estimateGrid = 512
const checkGrid = 421

// estimateSTL rejects ambiguous filling, large gaps and disagreement across
// directions. Agreement is not an error bound relative to an unknown design.
func estimateSTL(mesh []triangle) (float64, bool) {
	if len(mesh) < 4 || len(mesh) > 2_000_000 {
		return 0, false
	}
	box := meshBounds(mesh)
	size := box.Size()
	boxVolume := size[0] * size[1] * size[2]
	if !isFinite(boxVolume) || boxVolume <= 0 {
		return 0, false
	}
	center := box.Min.Add(size.Scale(.5))
	var sum, correction float64
	var area vector
	for _, t := range mesh {
		n := normal(t)
		area = area.Add(n)
		term := t[0].Sub(center).Dot(n)/6 - correction
		next := sum + term
		correction = (next - sum) - term
		sum = next
	}
	volume := math.Abs(sum)
	if !isFinite(volume) || volume/1000 <= 0 || volume > 4*boxVolume {
		return 0, false
	}
	// Moving the integration origin to any corner must barely affect the result.
	drift := (math.Abs(area[0])*size[0] + math.Abs(area[1])*size[1] + math.Abs(area[2])*size[2]) / 12
	if !isFinite(drift) || drift > volume*.005 {
		return 0, false
	}
	// Check the signed integral before collapsing multiply covered intervals.
	// Require sampled unions and overlap-corrected signed
	// integrals to agree, including the full depth of every unbalanced ray.
	lo, hi := math.Inf(1), 0.0
	rays := make([][]crossing, estimateGrid*estimateGrid)
	var total float64
	for _, grid := range [...]int{estimateGrid, checkGrid} {
		for axis := range 3 {
			sample, ok := rayVolume(mesh, box, axis, rays[:grid*grid], grid, math.Copysign(1, sum))
			if !ok || !isFinite(sample.filled+sample.unknown+sample.excess) {
				return 0, false
			}
			corrected := volume - sample.excess
			lo = min(lo, sample.filled, corrected-drift)
			hi = max(hi, sample.filled+sample.unknown, corrected+drift)
			if !consistentEstimate(lo, hi) || lo > boxVolume*(1+1e-12) {
				return 0, false
			}
			total += corrected
		}
	}
	return min(boxVolume, total/6), true
}

func consistentEstimate(lo, hi float64) bool {
	return isFinite(hi) && lo > 0 && hi >= lo && hi/lo <= 1.01
}

type raySample struct{ filled, excess, unknown float64 }

// rayVolume integrates positive winding, preserving cavities and counting
// overlaps once. Each unbalanced ray contributes its full possible depth.
func rayVolume(mesh []triangle, box bounds, axis int, rays [][]crossing, grid int, orientation float64) (raySample, bool) {
	size := box.Size()
	u, v := (axis+1)%3, (axis+2)%3
	sx, sy := float64(grid)/size[u], float64(grid)/size[v]
	work := 64_000_000
	hits := 2_000_000
	for _, t := range mesh {
		a, b, c := t[0].Sub(box.Min), t[1].Sub(box.Min), t[2].Sub(box.Min)
		x0, y0 := a[u]*sx, a[v]*sy
		x1, y1 := b[u]*sx, b[v]*sy
		x2, y2 := c[u]*sx, c[v]*sy
		if !isFinite(x0 + y0 + x1 + y1 + x2 + y2) {
			return raySample{}, false
		}
		dx1, dy1, dx2, dy2 := x1-x0, y1-y0, x2-x0, y2-y0
		det := dx1*dy2 - dx2*dy1
		if det == 0 {
			continue
		}
		left, right := int(math.Ceil(min(x0, x1, x2)-.5)), int(math.Ceil(max(x0, x1, x2)-.5))
		top, bottom := int(math.Ceil(min(y0, y1, y2)-.5)), int(math.Ceil(max(y0, y1, y2)-.5))
		if left == right || top == bottom {
			continue
		}
		work -= (right - left) * (bottom - top)
		if work < 0 || left < 0 || top < 0 || right > grid || bottom > grid {
			return raySample{}, false
		}
		for y := top; y < bottom; y++ {
			py := float64(y) + .5 - y0
			for x := left; x < right; x++ {
				px := float64(x) + .5 - x0
				p := (px*dy2 - py*dx2) / det
				q := (py*dx1 - px*dy1) / det
				if !(p >= 0 && q >= 0 && p+q <= 1) {
					continue
				}
				// Half-open edge ownership avoids double counting the shared diagonal.
				if p == 0 && !ownsEdge(-dx2, -dy2, det) || q == 0 && !ownsEdge(dx1, dy1, det) || p+q == 1 && !ownsEdge(dx2-dx1, dy2-dy1, det) {
					continue
				}
				depth := a[axis] + p*(b[axis]-a[axis]) + q*(c[axis]-a[axis])
				i := y*grid + x
				hits--
				if hits < 0 || len(rays[i]) >= 256 || !isFinite(depth) {
					return raySample{}, false
				}
				d := 1
				if det*orientation > 0 {
					d = -1
				}
				rays[i] = append(rays[i], crossing{depth, d})
			}
		}
	}
	var sample raySample
	cell := size[u] * size[v] / float64(len(rays))
	for i, ray := range rays {
		rays[i] = ray[:0]
		if len(ray) == 0 {
			continue
		}
		slices.SortFunc(ray, func(a, b crossing) int { return cmp.Compare(a.depth, b.depth) })
		var last, filled, excess, negative float64
		winding := 0
		for _, hit := range ray {
			span := hit.depth - last
			if winding > 0 {
				filled += span
				excess += float64(winding-1) * span
			} else if winding < 0 {
				negative -= float64(winding) * span
			}
			winding += hit.delta
			last = hit.depth
		}
		if winding != 0 {
			sample.unknown += size[axis] * cell
			continue
		}
		sample.filled += filled * cell
		sample.excess += excess * cell
		sample.unknown += negative * cell
	}
	return sample, true
}

// ownsEdge implements the top-left rule after orienting a projected edge.
func ownsEdge(dx, dy, det float64) bool { return (dy > 0 || dy == 0 && dx < 0) == (det > 0) }
