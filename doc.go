// Package volume3d calculates the geometric union volume of STL, OBJ, 3MF and
// STEP/STP models. Results use millimeters, cubic millimeters and cubic centimeters.
//
// STL and OBJ require an explicit input unit. 3MF and STEP use their own units.
// FastSTL opts into signed volume without testing for self-intersections.
// FastCAD sums STEP/STP solid volumes, counting overlapping regions repeatedly.
// Strict validation is the default. Volume does not include slicer infill, supports or waste.
//
// The SDK requires CGO_ENABLED=1 and prepared native dependencies. Strict mesh
// integration and union use Manifold; STEP uses Gmsh with OpenCASCADE. No
// custom build tags are needed. Builds without CGO are unsupported; the SDK has
// no optional backend or pure Go fallback.
// See README.md for native setup and supported geometry.
package volume3d
