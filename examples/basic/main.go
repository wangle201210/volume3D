package main

import (
	"fmt"
	"log"
	"os"

	"github.com/wangle201210/volume3D"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: go run ./examples/basic path/to/model.stl")
	}
	result, err := volume3d.CalculateFile(os.Args[1], volume3d.Options{Unit: volume3d.UnitMillimeter})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("volume: %.9g cm³; dimensions: %v mm; backend: %s\n", result.VolumeCM3, result.DimensionsMM, result.Backend)
}
