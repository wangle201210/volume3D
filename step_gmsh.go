package volume3d

/*
#cgo CFLAGS: -I${SRCDIR}/vendor-sdk/include
#cgo darwin LDFLAGS: -L${SRCDIR}/vendor-sdk/lib -lgmsh -Wl,-rpath,${SRCDIR}/vendor-sdk/lib
#cgo linux LDFLAGS: -L${SRCDIR}/vendor-sdk/lib -lgmsh -Wl,-rpath,${SRCDIR}/vendor-sdk/lib
#include <stdlib.h>
#include "gmshc.h"

static int fuse_all_solids(void) {
  int error=0;
  int *tags=NULL;
  size_t count=0;
  gmshModelOccGetEntities(&tags,&count,3,&error);
  if(error || count<=2) {gmshFree(tags);return error;}
  int *result=NULL;
  size_t result_n=0;
  int **mapping=NULL;
  size_t *mapping_n=NULL;
  size_t mapping_nn=0;
  gmshModelOccFuse(tags,2,tags+2,count-2,&result,&result_n,
    &mapping,&mapping_n,&mapping_nn,-1,1,1,&error);
  for(size_t i=0;i<mapping_nn;++i)gmshFree(mapping[i]);
  gmshFree(mapping);gmshFree(mapping_n);gmshFree(result);gmshFree(tags);
  return error;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"
)

var cadMutex sync.Mutex

// stepVolume keeps both import modes under the same global Gmsh lock and unit policy.
func stepVolume(filename string, fast bool) (float64, vector, int, error) {
	cadMutex.Lock()
	defer cadMutex.Unlock()
	var ierr C.int
	C.gmshInitialize(0, nil, 0, 0, &ierr)
	if ierr != 0 {
		return 0, vector{}, 0, fmt.Errorf("gmshInitialize: %d", ierr)
	}
	defer C.gmshFinalize(&ierr)
	name := C.CString("General.Terminal")
	defer C.free(unsafe.Pointer(name))
	C.gmshOptionSetNumber(name, 0, &ierr)
	if ierr != 0 {
		return 0, vector{}, 0, fmt.Errorf("set terminal: %d", ierr)
	}
	option := C.CString("Geometry.OCCTargetUnit")
	defer C.free(unsafe.Pointer(option))
	value := C.CString("MM")
	defer C.free(unsafe.Pointer(value))
	C.gmshOptionSetString(option, value, &ierr)
	if ierr != 0 {
		return 0, vector{}, 0, fmt.Errorf("set STEP unit: %d", ierr)
	}
	file := C.CString(filename)
	defer C.free(unsafe.Pointer(file))
	if fast {
		// Direct OCC import skips Gmsh model synchronization. Query only the
		// resulting volume entities below, never standalone faces or curves.
		var imported *C.int
		var n C.size_t
		format := C.CString("step")
		C.gmshModelOccImportShapes(file, &imported, &n, 1, format, &ierr)
		C.free(unsafe.Pointer(format))
		C.gmshFree(unsafe.Pointer(imported))
		if ierr != 0 {
			return 0, vector{}, 0, fmt.Errorf("gmshModelOccImportShapes: %d", ierr)
		}
	} else {
		// All source solids are consumed by fuse_all_solids. Fast unbinding avoids
		// repeated recursive boundary bookkeeping without changing the Boolean kernel.
		unbinding := C.CString("Geometry.OCCFastUnbind")
		defer C.free(unsafe.Pointer(unbinding))
		C.gmshOptionSetNumber(unbinding, 2, &ierr)
		if ierr != 0 {
			return 0, vector{}, 0, fmt.Errorf("set CAD Boolean unbinding: %d", ierr)
		}
		C.gmshOpen(file, &ierr)
		if ierr != 0 {
			return 0, vector{}, 0, fmt.Errorf("gmshOpen: %d", ierr)
		}
		if e := C.fuse_all_solids(); e != 0 {
			return 0, vector{}, 0, fmt.Errorf("CAD Boolean union failed: %d", e)
		}
	}
	var tags *C.int
	var count C.size_t
	C.gmshModelOccGetEntities(&tags, &count, 3, &ierr)
	if ierr != 0 {
		return 0, vector{}, 0, fmt.Errorf("get CAD solids: %d", ierr)
	}
	defer C.gmshFree(unsafe.Pointer(tags))
	if count == 0 {
		return 0, vector{}, 0, errors.New("STEP contains no CAD volume entities")
	}
	entities := unsafe.Slice(tags, int(count))
	var volume float64
	var box bounds
	for i := 0; i < len(entities); i += 2 {
		var mass C.double
		C.gmshModelOccGetMass(entities[i], entities[i+1], &mass, &ierr)
		if ierr != 0 {
			return 0, vector{}, 0, fmt.Errorf("get volume: %d", ierr)
		}
		if fast && (!isFinite(float64(mass)) || mass <= 0) {
			return 0, vector{}, 0, errors.New("invalid CAD solid volume")
		}
		volume += float64(mass)
		var x0, y0, z0, x1, y1, z1 C.double
		C.gmshModelOccGetBoundingBox(entities[i], entities[i+1], &x0, &y0, &z0, &x1, &y1, &z1, &ierr)
		if ierr != 0 {
			return 0, vector{}, 0, fmt.Errorf("get bounds: %d", ierr)
		}
		box.Add(vector{float64(x0), float64(y0), float64(z0)})
		box.Add(vector{float64(x1), float64(y1), float64(z1)})
	}
	return volume, box.Size(), int(count) / 2, nil
}
