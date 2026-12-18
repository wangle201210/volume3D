package volume3d

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Format selects a model decoder. STEP and STP are normalized to FormatSTEP.
type Format string

const (
	FormatSTL  Format = "stl"
	FormatOBJ  Format = "obj"
	Format3MF  Format = "3mf"
	FormatSTEP Format = "step"
	FormatSTP  Format = "stp"
)

// Unit is the source length unit used by STL/OBJ, which do not reliably encode it.
type Unit string

const (
	UnitMillimeter Unit = "mm"
	UnitCentimeter Unit = "cm"
	UnitMeter      Unit = "m"
	UnitInch       Unit = "inch"
	UnitFoot       Unit = "foot"
	UnitMicron     Unit = "micron"
)

// Backend identifies the implementation used for the returned volume.
type Backend string

const (
	// BackendSignedVolume integrates a single closed STL shell without intersection tests.
	BackendSignedVolume Backend = "signed-volume"
	// BackendEstimatedVolume denotes a cross-checked estimate, not a certified solid.
	BackendEstimatedVolume Backend = "estimated-volume"
	BackendManifold        Backend = "manifold"
	BackendOpenCASCADE     Backend = "opencascade"
)

// DefaultMaxBytes limits the input snapshot to 128 MiB unless Options overrides it.
const DefaultMaxBytes int64 = 128 << 20

// Options configures one calculation. The zero value works for 3MF and STEP.
type Options struct {
	// Format is required by Calculate and CalculateReader. CalculateFile infers
	// it from the filename extension unless this field is set explicitly.
	Format Format
	// Unit is required for STL/OBJ and ignored for formats with embedded units.
	Unit Unit
	// MaxBytes limits input size; zero uses DefaultMaxBytes, negative is invalid.
	MaxBytes int64
	// ExpectedSHA256 optionally verifies the input snapshot before calculation.
	ExpectedSHA256 string
	// TempDir is the parent for temporary STEP snapshots. Empty uses os.TempDir.
	// Files created by this package are removed before the call returns.
	TempDir string
	// RepairSTL permits bounded local repairs on a private mesh after strict
	// validation fails. It has no effect on other formats.
	RepairSTL bool
	// FastSTL permits signed volume for one closed, consistently wound shell.
	// Self-intersections can bias the result. Other meshes retain strict checks.
	FastSTL bool
	// EstimateSTL allows a bounded estimate only with FastSTL and only if
	// strict measurement and any requested local repair were unsuccessful.
	EstimateSTL bool
	// FastCAD sums imported STEP/STP solids without union. Overlaps count repeatedly.
	FastCAD bool
}

// Result describes a successful model calculation. On error, volume and dimension
// fields are zero; input metadata may still be returned for diagnostics.
type Result struct {
	File    string  `json:"file,omitempty"`
	Format  Format  `json:"format"`
	SHA256  string  `json:"sha256"`
	Backend Backend `json:"backend"`
	// Unit describes how source units were interpreted. All dimensions below
	// are normalized to millimeters, regardless of the source unit.
	Unit      string  `json:"unit"`
	VolumeMM3 float64 `json:"volume_mm3,omitzero"`
	VolumeCM3 float64 `json:"volume_cm3,omitzero"`
	// DimensionsMM contains X, Y, Z extents of the model bounds. CAD bounds
	// may be conservative estimates; they are not used to derive the volume.
	DimensionsMM [3]float64 `json:"dimensions_mm,omitzero"`
	Triangles    int        `json:"triangles,omitzero"`
	Instances    int        `json:"mesh_instances,omitzero"`
	Solids       int        `json:"cad_solids,omitzero"`
	Notes        []string   `json:"notes,omitempty"`
	// Repaired is true only when measurement required a validated in-memory repair.
	Repaired bool `json:"repaired,omitempty"`
}

var (
	ErrUnsupportedFormat = errors.New("unsupported model format")
	ErrInvalidOptions    = errors.New("invalid calculation options")
	ErrUnitRequired      = errors.New("STL/OBJ need an explicit unit")
	ErrInputTooLarge     = errors.New("model input exceeds size limit")
	ErrHashMismatch      = errors.New("download hash mismatch")
	ErrInvalidData       = errors.New("invalid model data")
	ErrInvalidGeometry   = errors.New("invalid or unsupported model geometry")
)

// Error adds operation and format context. Use errors.Is with the sentinel errors
// above, or errors.AsType[*Error] to inspect this context and its underlying cause.
type Error struct {
	Op     string
	Format Format
	Err    error
}

func (e *Error) Error() string {
	if e.Format == "" {
		return fmt.Sprintf("volume3d %s: %v", e.Op, e.Err)
	}
	return fmt.Sprintf("volume3d %s %s: %v", e.Op, e.Format, e.Err)
}
func (e *Error) Unwrap() error { return e.Err }

// CalculateFile reads a bounded snapshot of a local model and calculates its
// volume. It never rewrites the source file. It is safe to call concurrently.
func CalculateFile(filename string, options Options) (Result, error) {
	result := Result{File: filename}
	if options.Format == "" {
		options.Format = Format(filepath.Ext(filename))
	}
	format, err := normalizeFormat(options.Format)
	if err != nil {
		return result, apiError("format", options.Format, err)
	}
	options.Format = format
	file, err := os.Open(filename)
	if err != nil {
		return result, apiError("open", format, err)
	}
	defer file.Close()
	result, err = CalculateReader(file, options)
	result.File = filename
	return result, err
}

// CalculateReader reads at most MaxBytes plus one detection byte, then calculates
// the input volume. The reader remains owned by the caller and is not closed.
func CalculateReader(reader io.Reader, options Options) (Result, error) {
	if reader == nil {
		return Result{}, apiError("read", options.Format, fmt.Errorf("%w: nil reader", ErrInvalidOptions))
	}
	limit, err := inputLimit(options)
	if err != nil {
		return Result{}, apiError("options", options.Format, err)
	}
	readLimit := limit
	if readLimit < int64(^uint64(0)>>1) {
		readLimit++
	}
	data, err := io.ReadAll(io.LimitReader(reader, readLimit))
	if err != nil {
		return Result{}, apiError("read", options.Format, err)
	}
	if int64(len(data)) > limit {
		return Result{}, apiError("read", options.Format, ErrInputTooLarge)
	}
	return Calculate(data, options)
}

// Calculate calculates the volume of model bytes without modifying or retaining
// the input. 3MF is decoded in memory. STEP requires a temporary local snapshot,
// which is removed even when the CAD backend returns an error.
func Calculate(data []byte, options Options) (Result, error) {
	var result Result
	format, err := normalizeFormat(options.Format)
	if err != nil {
		return result, apiError("format", options.Format, err)
	}
	result.Format = format
	limit, err := inputLimit(options)
	if err != nil {
		return result, apiError("options", format, err)
	}
	if int64(len(data)) > limit {
		return result, apiError("read", format, ErrInputTooLarge)
	}
	result.SHA256 = fmt.Sprintf("%x", sha256.Sum256(data))
	if options.ExpectedSHA256 != "" {
		expected, err := hex.DecodeString(options.ExpectedSHA256)
		if err != nil || len(expected) != sha256.Size {
			return result, apiError("options", format, fmt.Errorf("%w: expected SHA256 must contain 64 hexadecimal characters", ErrInvalidOptions))
		}
		if !strings.EqualFold(options.ExpectedSHA256, result.SHA256) {
			return result, apiError("verify", format, ErrHashMismatch)
		}
	}
	if len(data) == 0 {
		return result, apiError("decode", format, fmt.Errorf("%w: empty input", ErrInvalidData))
	}
	if format == FormatSTEP {
		return calculateCAD(data, options, result)
	}
	result.Backend = BackendManifold
	var meshes [][]triangle
	switch format {
	case FormatSTL, FormatOBJ:
		if options.Unit == "" {
			return result, apiError("options", format, ErrUnitRequired)
		}
		scale, err := unitScale(string(options.Unit))
		if err != nil {
			return result, apiError("options", format, fmt.Errorf("%w: %w", ErrInvalidOptions, err))
		}
		result.Unit = string(options.Unit) + " (explicit assumption; format has no reliable unit)"
		var mesh []triangle
		if format == FormatSTL {
			mesh, err = readSTL(data)
		} else {
			mesh, err = readOBJ(data)
		}
		if err != nil {
			return result, apiError("decode", format, fmt.Errorf("%w: %w", ErrInvalidData, err))
		}
		for i := range mesh {
			for j := range 3 {
				mesh[i][j] = mesh[i][j].Scale(scale)
			}
		}
		if format == FormatSTL && options.FastSTL {
			if volume, size, ok := fastSTLVolume(mesh); ok {
				result.Backend = BackendSignedVolume
				result.VolumeMM3, result.VolumeCM3 = volume, volume/1000
				result.DimensionsMM, result.Triangles, result.Instances = size, len(mesh), 1
				result.Notes = []string{"Single closed shell with consistent winding. Signed volume may be inaccurate for self-intersections, which were not checked."}
				return result, nil
			}
		}
		meshes = [][]triangle{mesh}
	case Format3MF:
		result.Unit = "3MF model units converted to mm"
		meshes, err = read3MFData(data)
		if err != nil {
			return result, apiError("decode", format, fmt.Errorf("%w: %w", ErrInvalidData, err))
		}
	}
	volume, err := unionMeshes(meshes, format != Format3MF)
	if err != nil && format == FormatSTL && options.RepairSTL {
		// A repair must still pass the full solid checks.
		if measured, ok := repairedSTLVolume(meshes[0]); ok {
			volume, err, result.Repaired = measured, nil, true
		}
	}
	if err != nil && format == FormatSTL && options.FastSTL && options.EstimateSTL {
		if measured, ok := estimateSTL(meshes[0]); ok {
			result.Backend = BackendEstimatedVolume
			result.VolumeMM3, result.VolumeCM3 = measured, measured/1000
			result.DimensionsMM, result.Triangles, result.Instances = meshBounds(meshes[0]).Size(), len(meshes[0]), 1
			result.Notes = []string{"Estimated STL union. Cross-check spread at most 1%, not a guarantee of accuracy or printability."}
			return result, nil
		}
	}
	if err != nil {
		return result, apiError("geometry", format, fmt.Errorf("%w: %w", ErrInvalidGeometry, err))
	}
	var box bounds
	for _, mesh := range meshes {
		result.Triangles += len(mesh)
		for _, t := range mesh {
			for _, p := range t {
				box.Add(p)
			}
		}
	}
	result.VolumeMM3 = volume
	result.VolumeCM3 = volume / 1000
	result.DimensionsMM = box.Size()
	result.Instances = len(meshes)
	result.Notes = []string{"Closed shells and non-adjacent surface intersections checked; cavity containment uses winding numbers", "STL/OBJ globally reversed shell trees are normalized; 3MF Positive fill retains cavity winding", "All mesh volumes use native Manifold solid integration and Boolean union"}
	if result.Repaired {
		result.Notes = append(result.Notes, "Volume measured on a locally repaired STL copy. Hash, dimensions and face count describe the original file.")
	}
	return result, nil
}

func calculateCAD(data []byte, options Options, result Result) (Result, error) {
	result.Backend = BackendOpenCASCADE
	result.Unit = "file units converted to mm"
	dir, err := os.MkdirTemp(options.TempDir, "volume3d-")
	if err != nil {
		return result, apiError("snapshot", FormatSTEP, err)
	}
	defer os.RemoveAll(dir)
	filename := filepath.Join(dir, "model.step")
	if err := os.WriteFile(filename, data, 0600); err != nil {
		return result, apiError("snapshot", FormatSTEP, err)
	}
	volume, dimensions, solids, err := stepVolume(filename, options.FastCAD)
	if err != nil {
		return result, apiError("geometry", FormatSTEP, fmt.Errorf("%w: %w", ErrInvalidGeometry, err))
	}
	if !isFinite(volume) || volume <= 0 {
		return result, apiError("geometry", FormatSTEP, ErrInvalidGeometry)
	}
	result.VolumeMM3, result.VolumeCM3, result.DimensionsMM, result.Solids = volume, volume/1000, dimensions, solids
	if options.FastCAD {
		result.Notes = []string{"Imported CAD solid volumes are summed without union. Overlapping regions count repeatedly."}
	} else {
		result.Notes = []string{"CAD bodies are Boolean-unioned before volume integration"}
	}
	return result, nil
}

func normalizeFormat(format Format) (Format, error) {
	value := Format(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(string(format))), "."))
	switch value {
	case FormatSTL, FormatOBJ, Format3MF, FormatSTEP:
		return value, nil
	case FormatSTP:
		return FormatSTEP, nil
	}
	return "", fmt.Errorf("%w: %q", ErrUnsupportedFormat, format)
}
func inputLimit(options Options) (int64, error) {
	if options.MaxBytes < 0 {
		return 0, fmt.Errorf("%w: MaxBytes must not be negative", ErrInvalidOptions)
	}
	if options.MaxBytes == 0 {
		return DefaultMaxBytes, nil
	}
	return options.MaxBytes, nil
}
func apiError(op string, format Format, err error) error {
	return &Error{Op: op, Format: format, Err: err}
}
