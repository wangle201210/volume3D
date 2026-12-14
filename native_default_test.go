package volume3d_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/wangle201210/volume3D"
)

type nativeReference struct {
	File          string  `json:"file"`
	SHA256        string  `json:"sha256"`
	VolumeMM3     float64 `json:"volume_mm3"`
	ExpectedError string  `json:"expected_error,omitempty"`
}

func TestDefaultNativeBackendsAgainstReferences(t *testing.T) {
	data, err := os.ReadFile("testdata/reference-volumes.json")
	if err != nil {
		t.Fatal(err)
	}
	var refs []nativeReference
	if err := json.Unmarshal(data, &refs); err != nil {
		t.Fatal(err)
	}
	for _, ref := range refs {
		t.Run(ref.File, func(t *testing.T) {
			r, err := volume3d.CalculateFile(ref.File, volume3d.Options{Unit: volume3d.UnitMillimeter, ExpectedSHA256: ref.SHA256})
			retry, retryErr := volume3d.CalculateFile(ref.File, volume3d.Options{Unit: volume3d.UnitMillimeter, ExpectedSHA256: ref.SHA256, RepairSTL: true})
			if (err == nil) != (retryErr == nil) || !reflect.DeepEqual(r, retry) {
				t.Fatalf("repair option changed reference result: %+v, %v", retry, retryErr)
			}
			if ref.ExpectedError != "" {
				if err == nil || !strings.Contains(err.Error(), ref.ExpectedError) {
					t.Fatalf("expected %q, got %v", ref.ExpectedError, err)
				}
				if r.VolumeMM3 != 0 {
					t.Fatal("rejected model returned volume")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(r.VolumeMM3-ref.VolumeMM3) > max(1e-20, math.Abs(ref.VolumeMM3)*1e-8) {
				t.Fatalf("got %.16g, want %.16g mm³", r.VolumeMM3, ref.VolumeMM3)
			}
			want := volume3d.BackendManifold
			if ext := strings.ToLower(filepath.Ext(ref.File)); ext == ".step" || ext == ".stp" {
				want = volume3d.BackendOpenCASCADE
			}
			if r.Backend != want {
				t.Fatalf("unexpected backend %q; want %q", r.Backend, want)
			}
		})
	}
}
