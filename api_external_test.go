package volume3d_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/iotest"

	"github.com/wangle201210/volume3D"
)

func TestPublicFileBytesAndReader(t *testing.T) {
	for _, tc := range []struct {
		file   string
		format volume3d.Format
		unit   volume3d.Unit
	}{
		{"testdata/samples/cube_binary.stl", volume3d.FormatSTL, volume3d.UnitMillimeter},
		{"testdata/samples/box.obj", volume3d.FormatOBJ, volume3d.UnitMillimeter},
		{"testdata/samples/box.3mf", volume3d.Format3MF, ""},
	} {
		t.Run(tc.file, func(t *testing.T) {
			data, err := os.ReadFile(tc.file)
			if err != nil {
				t.Fatal(err)
			}
			original := bytes.Clone(data)
			opts := volume3d.Options{Format: tc.format, Unit: tc.unit, TempDir: filepath.Join(t.TempDir(), "does-not-exist")}
			file, err := volume3d.CalculateFile(tc.file, opts)
			if err != nil {
				t.Fatal(err)
			}
			memory, err := volume3d.Calculate(data, opts)
			if err != nil {
				t.Fatal(err)
			}
			reader, err := volume3d.CalculateReader(bytes.NewReader(data), opts)
			if err != nil {
				t.Fatal(err)
			}
			for _, result := range []volume3d.Result{memory, reader} {
				if result.VolumeMM3 != file.VolumeMM3 || result.DimensionsMM != file.DimensionsMM || result.SHA256 != file.SHA256 || result.Format != file.Format {
					t.Fatalf("entry points disagree: %#v vs %#v", result, file)
				}
			}
			if !bytes.Equal(data, original) {
				t.Fatal("SDK modified the input buffer")
			}
		})
	}
}

func TestPublicErrorClassification(t *testing.T) {
	data, err := os.ReadFile("testdata/samples/box.obj")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		data    []byte
		options volume3d.Options
		want    error
	}{
		{"format", data, volume3d.Options{Format: "unknown"}, volume3d.ErrUnsupportedFormat},
		{"unit", data, volume3d.Options{Format: volume3d.FormatOBJ}, volume3d.ErrUnitRequired},
		{"bad_unit", data, volume3d.Options{Format: volume3d.FormatOBJ, Unit: "unknown"}, volume3d.ErrInvalidOptions},
		{"size", data, volume3d.Options{Format: volume3d.FormatOBJ, Unit: volume3d.UnitMillimeter, MaxBytes: int64(len(data) - 1)}, volume3d.ErrInputTooLarge},
		{"negative_limit", data, volume3d.Options{Format: volume3d.FormatOBJ, MaxBytes: -1}, volume3d.ErrInvalidOptions},
		{"hash", data, volume3d.Options{Format: volume3d.FormatOBJ, ExpectedSHA256: string(bytes.Repeat([]byte("0"), 64))}, volume3d.ErrHashMismatch},
		{"bad_hash", data, volume3d.Options{Format: volume3d.FormatOBJ, ExpectedSHA256: "invalid"}, volume3d.ErrInvalidOptions},
		{"empty", nil, volume3d.Options{Format: volume3d.Format3MF}, volume3d.ErrInvalidData},
		{"bad_zip", []byte("not a ZIP"), volume3d.Options{Format: volume3d.Format3MF}, volume3d.ErrInvalidData},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := volume3d.Calculate(tc.data, tc.options)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if _, ok := errors.AsType[*volume3d.Error](err); !ok {
				t.Fatalf("missing typed SDK context: %T", err)
			}
			if result.VolumeMM3 != 0 || result.VolumeCM3 != 0 || result.DimensionsMM != [3]float64{} {
				t.Fatal("error returned partial geometry metrics")
			}
		})
	}
	_, err = volume3d.CalculateFile("testdata/samples/cube_missing_corner.stl", volume3d.Options{Unit: volume3d.UnitMillimeter})
	if !errors.Is(err, volume3d.ErrInvalidGeometry) {
		t.Fatalf("got %v", err)
	}
	want := errors.New("reader failed")
	_, err = volume3d.CalculateReader(iotest.ErrReader(want), volume3d.Options{Format: volume3d.FormatSTL})
	if !errors.Is(err, want) {
		t.Fatalf("reader error was not preserved: %v", err)
	}
	_, err = volume3d.CalculateReader(nil, volume3d.Options{})
	if !errors.Is(err, volume3d.ErrInvalidOptions) {
		t.Fatalf("nil reader: %v", err)
	}
}

func TestPublicReaderLimit(t *testing.T) {
	reader := bytes.NewReader(bytes.Repeat([]byte("x"), 1000))
	_, err := volume3d.CalculateReader(reader, volume3d.Options{Format: volume3d.FormatSTL, MaxBytes: 10})
	if !errors.Is(err, volume3d.ErrInputTooLarge) {
		t.Fatalf("got %v", err)
	}
	if reader.Len() != 989 {
		t.Fatalf("read past bounded input: remaining %d", reader.Len())
	}
}

func TestPublicConcurrentUse(t *testing.T) {
	data, err := os.ReadFile("testdata/samples/box.3mf")
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 16)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			result, err := volume3d.CalculateReader(bytes.NewReader(data), volume3d.Options{Format: volume3d.Format3MF})
			if err == nil && result.VolumeCM3 != 6 {
				err = fmt.Errorf("got %g cm³", result.VolumeCM3)
			}
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestPublicSTEPBytesAndCleanup(t *testing.T) {
	data, err := os.ReadFile("testdata/samples/red_cube_blue_cylinder.step")
	if err != nil {
		t.Fatal(err)
	}
	temp := t.TempDir()
	opts := volume3d.Options{Format: volume3d.FormatSTP, TempDir: temp}
	result, err := volume3d.CalculateReader(bytes.NewReader(data), opts)
	if err != nil {
		t.Fatal(err)
	}
	if result.Format != volume3d.FormatSTEP || result.VolumeMM3 < 1785.39816339 || result.VolumeMM3 > 1785.39816341 {
		t.Fatalf("unexpected STEP result: %#v", result)
	}
	broken, err := os.ReadFile("testdata/samples/cube.step")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := volume3d.Calculate(broken, opts); !errors.Is(err, volume3d.ErrInvalidGeometry) {
		t.Fatalf("bad CAD: %v", err)
	}
	entries, err := os.ReadDir(temp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("STEP temporary snapshots leaked: %v", entries)
	}
}

func ExampleCalculateFile() {
	result, err := volume3d.CalculateFile("testdata/samples/box.3mf", volume3d.Options{})
	if err != nil {
		panic(err)
	}
	fmt.Printf("%.1f cm³\n", result.VolumeCM3)
	// Output: 6.0 cm³
}

func TestPublicConcurrentNativeCalls(t *testing.T) {
	cad, err := os.ReadFile("testdata/samples/red_cube_blue_cylinder.step")
	if err != nil {
		t.Fatal(err)
	}
	mesh, err := os.ReadFile("testdata/regression/audit/overlap_components.3mf")
	if err != nil {
		t.Fatal(err)
	}
	temp := t.TempDir()
	errs := make(chan error, 8)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			r, err := volume3d.Calculate(cad, volume3d.Options{Format: volume3d.FormatSTEP, TempDir: temp})
			if err == nil && (r.VolumeMM3 < 1785.39816339 || r.VolumeMM3 > 1785.39816341) {
				err = fmt.Errorf("unexpected concurrent CAD volume %g", r.VolumeMM3)
			}
			errs <- err
		})
		wg.Go(func() {
			r, err := volume3d.Calculate(mesh, volume3d.Options{Format: volume3d.Format3MF})
			if err == nil && r.VolumeMM3 != 15 {
				err = fmt.Errorf("unexpected concurrent union volume %g", r.VolumeMM3)
			}
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(temp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("concurrent snapshots leaked: %v", entries)
	}
}
