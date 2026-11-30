package volume3d

type testSource struct {
	File   string `json:"file"`
	Unit   string `json:"unit"`
	SHA256 string `json:"sha256"`
}

func calculateFixture(source testSource) (Result, error) {
	return CalculateFile(source.File, Options{Unit: Unit(source.Unit), ExpectedSHA256: source.SHA256})
}
