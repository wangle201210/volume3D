package volume3d

import (
	"errors"
	"fmt"
	"strings"
)

func unitScale(unit string) (float64, error) {
	switch strings.ToLower(unit) {
	case "mm", "millimeter":
		return 1, nil
	case "cm", "centimeter":
		return 10, nil
	case "m", "meter":
		return 1000, nil
	case "inch":
		return 25.4, nil
	case "foot":
		return 304.8, nil
	case "micron":
		return 0.001, nil
	case "":
		return 0, errors.New("unit not set")
	default:
		return 0, fmt.Errorf("unknown unit %q", unit)
	}
}
