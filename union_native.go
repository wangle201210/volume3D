package volume3d

/*
#cgo CXXFLAGS: -std=c++17 -I${SRCDIR}/vendor-manifold/include -I${SRCDIR}/vendor-manifold/build/include
#cgo darwin LDFLAGS: ${SRCDIR}/vendor-manifold/build/src/libmanifold.a
#cgo linux LDFLAGS: ${SRCDIR}/vendor-manifold/build/src/libmanifold.a -lstdc++ -lm
#include <stddef.h>
#include <stdint.h>
int volume_union(const double *vertices,const uint64_t *indices,const size_t *vertex_offsets,const size_t *index_offsets,size_t count,double *volume,char *error,size_t error_size);
*/
import "C"

import (
	"fmt"
	"unsafe"
)

func nativeUnionVolume(solids [][]triangle) (float64, error) {
	// For closed shells the typical vertex count is about half the
	// number of triangles. These are capacity hints, never geometry limits.
	faces := 0
	for _, solid := range solids {
		faces += len(solid)
	}
	vertices := make([]C.double, 0, 3*(faces/2+2*len(solids)))
	indices := make([]C.uint64_t, 0, 3*faces)
	vo, io := []C.size_t{0}, []C.size_t{0}
	for _, solid := range solids {
		ids := make(map[vector]C.uint64_t, len(solid)/2+2)
		for _, t := range solid {
			for _, p := range t {
				id, ok := ids[p]
				if !ok {
					id = C.uint64_t(len(ids))
					ids[p] = id
					for _, x := range p {
						vertices = append(vertices, C.double(x))
					}
				}
				indices = append(indices, id)
			}
		}
		vo = append(vo, C.size_t(len(vertices)))
		io = append(io, C.size_t(len(indices)))
	}
	var volume C.double
	errbuf := make([]C.char, 512)
	status := C.volume_union(&vertices[0], &indices[0], &vo[0], &io[0], C.size_t(len(solids)), &volume, &errbuf[0], C.size_t(len(errbuf)))
	if status != 0 {
		return 0, fmt.Errorf("Manifold Boolean union: %s", C.GoString((*C.char)(unsafe.Pointer(&errbuf[0]))))
	}
	return float64(volume), nil
}
