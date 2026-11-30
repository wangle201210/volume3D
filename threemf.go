package volume3d

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
)

type model3MF struct {
	XMLName            xml.Name    `xml:"model"`
	Unit               string      `xml:"unit,attr"`
	RequiredExtensions string      `xml:"requiredextensions,attr"`
	Attributes         []xml.Attr  `xml:",any,attr"`
	Objects            []object3MF `xml:"resources>object"`
	Items              []item3MF   `xml:"build>item"`
}
type object3MF struct {
	ID         int            `xml:"id,attr"`
	Type       string         `xml:"type,attr"`
	Mesh       *mesh3MF       `xml:"mesh"`
	Components []component3MF `xml:"components>component"`
}
type mesh3MF struct {
	Vertices  []vertex3MF   `xml:"vertices>vertex"`
	Triangles []triangle3MF `xml:"triangles>triangle"`
}
type vertex3MF struct {
	X float64 `xml:"x,attr"`
	Y float64 `xml:"y,attr"`
	Z float64 `xml:"z,attr"`
}
type triangle3MF struct {
	V1 int `xml:"v1,attr"`
	V2 int `xml:"v2,attr"`
	V3 int `xml:"v3,attr"`
}
type component3MF struct {
	ObjectID  int    `xml:"objectid,attr"`
	Transform string `xml:"transform,attr"`
	Path      string `xml:"path,attr"`
}
type item3MF struct {
	ObjectID  int    `xml:"objectid,attr"`
	Transform string `xml:"transform,attr"`
	Path      string `xml:"path,attr"`
	Printable string `xml:"printable,attr"`
}
type relationships3MF struct {
	Relationships []relationship3MF `xml:"Relationship"`
}
type relationship3MF struct {
	Target string `xml:"Target,attr"`
	Type   string `xml:"Type,attr"`
}
type transform3MF [12]float64

func (m transform3MF) Apply(v vector) vector {
	return vector{m[0]*v[0] + m[3]*v[1] + m[6]*v[2] + m[9], m[1]*v[0] + m[4]*v[1] + m[7]*v[2] + m[10], m[2]*v[0] + m[5]*v[1] + m[8]*v[2] + m[11]}
}
func matrix3MF(raw string, scale float64) (transform3MF, error) {
	m := transform3MF{1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0}
	if raw == "" {
		return m, nil
	}
	f := strings.Fields(raw)
	if len(f) != 12 {
		return m, errors.New("3MF transform must have 12 numbers")
	}
	for i, s := range f {
		n, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return m, err
		}
		m[i] = n
		if !isFinite(n) {
			return m, errors.New("3MF transform contains non-finite values")
		}
	}
	if m.determinant() == 0 {
		return m, errors.New("3MF transform is singular")
	}
	for i := 9; i < 12; i++ {
		m[i] *= scale
	}
	return m, nil
}

func (m transform3MF) determinant() float64 {
	return m[0]*(m[4]*m[8]-m[7]*m[5]) - m[3]*(m[1]*m[8]-m[7]*m[2]) + m[6]*(m[1]*m[5]-m[4]*m[2])
}

func read3MFData(data []byte) ([][]triangle, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	models := make(map[string]model3MF)
	root := ""
	for _, file := range z.File {
		if file.Name != "_rels/.rels" && !strings.HasSuffix(file.Name, ".model") {
			continue
		}
		if file.UncompressedSize64 > 64<<20 {
			return nil, errors.New("3MF model part exceeds the 64 MiB size limit")
		}
		r, err := file.Open()
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			return nil, err
		}
		if file.Name == "_rels/.rels" {
			var rels relationships3MF
			if err := xml.Unmarshal(data, &rels); err != nil {
				return nil, err
			}
			for _, rel := range rels.Relationships {
				if strings.HasSuffix(rel.Type, "/3dmodel") {
					root = strings.TrimPrefix(path.Clean(rel.Target), "/")
					break
				}
			}
		} else {
			var model model3MF
			if err := xml.Unmarshal(data, &model); err != nil {
				return nil, err
			}
			models[file.Name] = model
		}
	}
	model, ok := models[root]
	if !ok {
		return nil, errors.New("3MF root model relationship missing")
	}
	var out [][]triangle
	active := make(map[string]bool)
	var walk func(string, int, []transform3MF) error
	walk = func(part string, id int, chain []transform3MF) error {
		key := fmt.Sprintf("%s#%d", part, id)
		if active[key] {
			return errors.New("cyclic 3MF component reference")
		}
		active[key] = true
		defer delete(active, key)
		model, ok := models[part]
		if !ok {
			return fmt.Errorf("3MF model part %q missing", part)
		}
		scale, err := modelScale3MF(model)
		if err != nil {
			return err
		}
		var object *object3MF
		for i := range model.Objects {
			if model.Objects[i].ID == id {
				object = &model.Objects[i]
				break
			}
		}
		if object == nil {
			return fmt.Errorf("3MF object %d missing", id)
		}
		if object.Type != "" && object.Type != "model" {
			return fmt.Errorf("3MF object type %q requires explicit handling", object.Type)
		}
		if object.Mesh != nil {
			orientation := 1.0
			for _, matrix := range chain {
				if matrix.determinant() < 0 {
					orientation = -orientation
				}
			}
			mesh := make([]triangle, len(object.Mesh.Triangles))
			for i, face := range object.Mesh.Triangles {
				for j, index := range [3]int{face.V1, face.V2, face.V3} {
					if index < 0 || index >= len(object.Mesh.Vertices) {
						return errors.New("3MF vertex index out of range")
					}
					p := object.Mesh.Vertices[index]
					v := vector{p.X * scale, p.Y * scale, p.Z * scale}
					for k := len(chain) - 1; k >= 0; k-- {
						v = chain[k].Apply(v)
					}
					mesh[i][j] = v
				}
				if orientation < 0 {
					mesh[i][1], mesh[i][2] = mesh[i][2], mesh[i][1]
				}
			}
			out = append(out, mesh)
		}
		for _, c := range object.Components {
			m, err := matrix3MF(c.Transform, scale)
			if err != nil {
				return err
			}
			child := part
			if c.Path != "" {
				child = resolvePart3MF(part, c.Path)
			}
			if err := walk(child, c.ObjectID, append(chain, m)); err != nil {
				return err
			}
		}
		if object.Mesh == nil && len(object.Components) == 0 {
			return errors.New("3MF object has no supported mesh/components")
		}
		return nil
	}
	scale, err := modelScale3MF(model)
	if err != nil {
		return nil, err
	}
	for _, item := range model.Items {
		if item.Printable == "false" || item.Printable == "0" {
			continue
		}
		m, err := matrix3MF(item.Transform, scale)
		if err != nil {
			return nil, err
		}
		part := root
		if item.Path != "" {
			part = resolvePart3MF(root, item.Path)
		}
		if err := walk(part, item.ObjectID, []transform3MF{m}); err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return nil, errors.New("3MF has no printable mesh instances")
	}
	return out, nil
}
func modelScale3MF(m model3MF) (float64, error) {
	for prefix := range strings.FieldsSeq(m.RequiredExtensions) {
		uri := ""
		for _, a := range m.Attributes {
			if a.Name.Space == "xmlns" && a.Name.Local == prefix {
				uri = a.Value
			}
		}
		if uri != "http://schemas.microsoft.com/3dmanufacturing/production/2015/06" && uri != "http://schemas.microsoft.com/3dmanufacturing/material/2015/02" {
			return 0, fmt.Errorf("unsupported required 3MF extension %q (%s)", prefix, uri)
		}
	}
	if m.Unit == "" {
		return 1, nil
	}
	return unitScale(m.Unit)
}
func resolvePart3MF(parent, target string) string {
	if strings.HasPrefix(target, "/") {
		return strings.TrimPrefix(path.Clean(target), "/")
	}
	return path.Join(path.Dir(parent), target)
}
