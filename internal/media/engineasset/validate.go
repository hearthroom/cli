// Package engineasset checks self-contained engine exports without executing
// or decoding model data. It has no network, storage or feature flag dependencies.
package engineasset

import (
	"bytes"
	"encoding/binary"
	"math"
	"math/bits"
	"path"
	"strconv"
	"strings"
)

type Issue struct {
	Reason, Extension string
	Estimated, Limit  uint64
}

func (i *Issue) Error() string { return i.Reason }

const (
	dimension = 16384
	textures  = 512 << 20
	geometry  = 256 << 20
)

func invalid() *Issue { return &Issue{Reason: "engine_format_invalid"} }
func limit(n, max uint64) *Issue {
	if n <= max {
		return nil
	}
	r := "engine_texture_limit"
	if max == geometry {
		r = "engine_geometry_limit"
	}
	return &Issue{Reason: r, Estimated: n, Limit: max}
}
func product(values ...uint64) uint64 {
	n := uint64(1)
	for _, v := range values {
		if v != 0 && n > math.MaxUint64/v {
			return math.MaxUint64
		}
		n *= v
	}
	return n
}

func Validate(name string, data []byte) *Issue {
	if len(data) == 0 || len(data) > 100<<20 {
		return invalid()
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".hdr":
		return radiance(data)
	case ".ktx2":
		_, err := ktx(data)
		return err
	case ".glb":
		return model(data, false)
	case ".vrm":
		return model(data, true)
	}
	return invalid()
}

func radiance(b []byte) *Issue {
	line := func() string {
		var s []byte
		s, b, _ = bytes.Cut(b, []byte{'\n'})
		return string(bytes.TrimSuffix(s, []byte{'\r'}))
	}
	if sig := line(); sig != "#?RADIANCE" && sig != "#?RGBE" {
		return invalid()
	}
	ok := false
	for s := line(); s != ""; s = line() {
		if strings.HasPrefix(s, "FORMAT=") {
			if ok || s != "FORMAT=32-bit_rle_rgbe" {
				return invalid()
			}
			ok = true
		}
	}
	axes := strings.Fields(line())
	axis := func(s string) bool { return s == "-X" || s == "+X" || s == "-Y" || s == "+Y" }
	if !ok || len(axes) != 4 || !axis(axes[0]) || !axis(axes[2]) || axes[0][1] == axes[2][1] {
		return invalid()
	}
	h, e := strconv.ParseUint(axes[1], 10, 32)
	w, f := strconv.ParseUint(axes[3], 10, 32)
	if e != nil || f != nil || h*w == 0 {
		return invalid()
	}
	if issue := limit(max(w, h), dimension); issue != nil {
		return issue
	}
	if issue := limit(w*h*8, textures); issue != nil {
		return issue
	}
	for range h {
		if len(b) < 4 {
			return invalid()
		}
		if w >= 8 && b[0] == 2 && b[1] == 2 && b[2] < 128 {
			if uint64(binary.BigEndian.Uint16(b[2:])) != w {
				return invalid()
			}
			b = b[4:]
			for range 4 {
				for left := int(w); left > 0; {
					if len(b) < 2 || b[0] == 0 {
						return invalid()
					}
					n := int(b[0])
					b = b[1:]
					size := n
					if n > 128 {
						n -= 128
						size = 1
					}
					if n > left || size > len(b) {
						return invalid()
					}
					b = b[size:]
					left -= n
				}
			}
			continue
		}
		// Flat pixels and original Radiance repeated-pixel runs.
		shift := 0
		needHi := false
		for left := int(w); left > 0; {
			if len(b) < 4 {
				return invalid()
			}
			if b[0] == 1 && b[1] == 1 && b[2] == 1 {
				if left == int(w) || shift > 8 || (shift == 8 && b[3] == 0) {
					return invalid()
				}
				n := int(b[3]) << shift
				if n > left {
					return invalid()
				}
				left -= n
				needHi = shift == 0 && b[3] == 0
				shift += 8
			} else {
				if needHi {
					return invalid()
				}
				left--
				shift = 0
			}
			b = b[4:]
		}
		if needHi {
			return invalid()
		}
	}
	if len(b) != 0 {
		return invalid()
	}
	return nil
}

func u32(b []byte) uint64                  { return uint64(binary.LittleEndian.Uint32(b)) }
func u64(b []byte) uint64                  { return binary.LittleEndian.Uint64(b) }
func fits(start, length, size uint64) bool { return start <= size && length <= size-start }

func ktx(b []byte) (uint64, *Issue) {
	if len(b) < 104 || string(b[:12]) != "\xabKTX 20\xbb\r\n\x1a\n" {
		return 0, invalid()
	}
	format, unit := u32(b[12:]), u32(b[16:])
	w, h, d := u32(b[20:]), u32(b[24:]), u32(b[28:])
	layers, faces, levels, scheme := u32(b[32:]), u32(b[36:]), max(1, u32(b[40:])), u32(b[44:])
	if w == 0 || d != 0 && h == 0 || faces != 1 && (faces != 6 || w != h || d != 0) || levels > uint64(bits.Len64(max(w, h, d))) || unit != 1 && unit != 2 && unit != 4 && unit != 8 || scheme > 3 {
		return 0, invalid()
	}
	if issue := limit(max(w, h, d), dimension); issue != nil {
		return 0, issue
	}
	size := uint64(len(b))
	end := 80 + 24*levels
	region := func(start, n, alignment uint64) bool {
		if n == 0 {
			return start == 0
		}
		if start < end || start%alignment != 0 || !fits(start, n, size) {
			return false
		}
		end = start + n
		return true
	}
	df, dl := u32(b[48:]), u32(b[52:])
	sg, sl := u64(b[64:]), u64(b[72:])
	if dl < 28 || !region(df, dl, 4) || u32(b[df:]) != dl || !region(u32(b[56:]), u32(b[60:]), 4) || !region(sg, sl, 8) {
		return 0, invalid()
	}
	color := b[df+12]
	if scheme == 1 && (format != 0 || color != 163 || sl < 20) || scheme != 1 && sl != 0 || format == 0 && scheme != 1 && color != 166 {
		return 0, invalid()
	}
	total := uint64(0)
	// File order is smallest level first, opposite the index order.
	for i := int(levels) - 1; i >= 0; i-- {
		entry := b[80+24*i:]
		off, n, raw := u64(entry), u64(entry[8:]), u64(entry[16:])
		if n == 0 || !region(off, n, 1) || scheme == 0 && raw != n || (scheme == 1) != (raw == 0) {
			return 0, invalid()
		}
		x, y, z := max(1, w>>i), max(1, h>>i), max(1, d>>i)
		amount := max(product(x, y, z, max(1, layers), faces, 4), raw)
		if amount > textures-total {
			return 0, limit(min(amount, math.MaxUint64-total)+total, textures)
		}
		total += amount
		// Native BC/ETC and UASTC have a fixed number of bytes per 4x4 block.
		if format >= 131 && format <= 156 || format == 0 && color == 166 {
			block := uint64(16)
			if format >= 131 && format <= 134 || format == 139 || format == 140 || format >= 147 && format <= 150 || format == 153 || format == 154 {
				block = 8
			}
			if raw != product((x+3)/4, (y+3)/4, z, max(1, layers), faces, block) {
				return 0, invalid()
			}
		}
	}
	if end != size {
		return 0, invalid()
	}
	return total, nil
}
