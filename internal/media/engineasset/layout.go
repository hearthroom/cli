package engineasset

// A virtual meshopt fallback has a declared length and no readable bytes.
// Only decoded views may refer to it. Never allocate the declared output.
func (d *document) layout(bin []byte) ([][]byte, *Issue) {
	buffers := make([][]byte, len(d.Buffers))
	outputs := make(map[int]bool)
	for _, v := range d.BufferViews {
		if v.Buffer != nil && v.Extensions.Mesh != nil {
			outputs[*v.Buffer] = true
		}
	}
	for i, b := range d.Buffers {
		n := int(b.ByteLength)
		if n == 0 {
			return nil, invalid()
		}
		switch {
		case b.URI != nil:
			kind, body := dataURI(*b.URI)
			if kind != "application/octet-stream" && kind != "application/gltf-buffer" || len(body) != n {
				return nil, invalid()
			}
			buffers[i] = body
		case i == 0 && bin != nil:
			if n > len(bin) || len(bin)-n > 3 {
				return nil, invalid()
			}
			buffers[i] = bin[:n]
			bin = nil
		case i == 0 || !b.Extensions.Mesh.Fallback && !outputs[i]:
			return nil, invalid()
		}
	}
	if bin != nil {
		return nil, invalid()
	}
	total := uint64(0)
	seen := map[[6]uint64]bool{}
	for _, v := range d.BufferViews {
		if !valid(v.Buffer, len(buffers)) || v.ByteLength == 0 || !fits(uint64(v.ByteOffset), uint64(v.ByteLength), uint64(d.Buffers[*v.Buffer].ByteLength)) || v.ByteStride.set && (v.ByteStride.val < 4 || v.ByteStride.val > 252 || v.ByteStride.val%4 != 0) {
			return nil, invalid()
		}
		m := v.Extensions.Mesh
		if m == nil {
			if buffers[*v.Buffer] == nil {
				return nil, invalid()
			}
			continue
		}
		if !valid(m.Buffer, len(buffers)) || m.ByteLength == 0 || !fits(uint64(m.ByteOffset), uint64(m.ByteLength), uint64(len(buffers[*m.Buffer]))) || m.Count == 0 || m.ByteStride == 0 || v.ByteStride.set && v.ByteStride.val != m.ByteStride {
			return nil, invalid()
		}
		switch m.Filter {
		case "", "NONE", "OCTAHEDRAL", "QUATERNION", "EXPONENTIAL":
		default:
			return nil, invalid()
		}
		switch m.Mode {
		case "ATTRIBUTES":
			if m.ByteStride%4 != 0 || m.ByteStride > 256 {
				return nil, invalid()
			}
		case "INDICES", "TRIANGLES":
			if m.ByteStride != 2 && m.ByteStride != 4 || m.Mode == "TRIANGLES" && m.Count%3 != 0 {
				return nil, invalid()
			}
		default:
			return nil, invalid()
		}
		output := uint64(m.Count) * uint64(m.ByteStride)
		if output != uint64(v.ByteLength) {
			return nil, invalid()
		}
		key := [6]uint64{uint64(*v.Buffer), uint64(v.ByteOffset), output, uint64(*m.Buffer), uint64(m.ByteOffset), uint64(m.ByteLength)}
		if !seen[key] {
			total += output
			seen[key] = true
		}
		if issue := limit(total, geometry); issue != nil {
			return nil, issue
		}
	}
	// Count identical base ranges once and sparse values separately.
	for _, a := range d.Accessors {
		n, width := uint64(a.Count), component(a.ComponentType)
		elems := map[string]uint64{"SCALAR": 1, "VEC2": 2, "VEC3": 3, "VEC4": 4, "MAT2": 4, "MAT3": 9, "MAT4": 16}[a.Type]
		if n == 0 || width == 0 || elems == 0 {
			return nil, invalid()
		}
		size := width * elems
		stride := size
		if a.Type == "MAT2" && width == 1 {
			stride = 8
		}
		if a.Type == "MAT3" && width < 4 {
			stride = 12 * width
		}
		baseBytes := n * size
		if a.BufferView != nil {
			if !valid(a.BufferView, len(d.BufferViews)) {
				return nil, invalid()
			}
			v := d.BufferViews[*a.BufferView]
			start := uint64(v.ByteOffset) + uint64(a.ByteOffset)
			if start%width != 0 || uint64(a.ByteOffset)%width != 0 {
				return nil, invalid()
			}
			if v.ByteStride.set {
				if uint64(v.ByteStride.val) < stride {
					return nil, invalid()
				}
				stride = uint64(v.ByteStride.val)
			}
			if !fits(uint64(a.ByteOffset), (n-1)*stride+size, uint64(v.ByteLength)) {
				return nil, invalid()
			}
			key := [6]uint64{uint64(*v.Buffer), start, n, stride, size, 0}
			if v.Extensions.Mesh != nil || seen[key] {
				baseBytes = 0
			}
			seen[key] = true
		} else if a.ByteOffset != 0 {
			return nil, invalid()
		}
		if s := a.Sparse; s != nil {
			k := uint64(s.Count)
			total += k * size
			typ := s.Indices.ComponentType
			if k == 0 || k > n || typ != 5121 && typ != 5123 && typ != 5125 || !d.region(s.Indices.BufferView, s.Indices.ByteOffset, k*component(typ)) || !d.region(s.Values.BufferView, s.Values.ByteOffset, k*size) {
				return nil, invalid()
			}
		}
		total += baseBytes
		if issue := limit(total, geometry); issue != nil {
			return nil, issue
		}
	}
	return buffers, nil
}

func component(t uint32) uint64 {
	switch t {
	case 5120, 5121:
		return 1
	case 5122, 5123:
		return 2
	case 5125, 5126:
		return 4
	}
	return 0
}

func (d *document) region(index *int, offset uint32, n uint64) bool {
	return valid(index, len(d.BufferViews)) && fits(uint64(offset), n, uint64(d.BufferViews[*index].ByteLength))
}
