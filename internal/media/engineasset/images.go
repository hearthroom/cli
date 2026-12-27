package engineasset

import (
	"encoding/binary"
)

const maxInlineImageHeaders = 1024

func (d *document) images(buffers [][]byte) *Issue {
	total := uint64(0)
	inlineHeaders := 0
	seen := map[[3]uint32]string{}
	inline := map[string]string{}
	formats := make([]string, len(d.Images))
	for i, img := range d.Images {
		kind := img.MimeType
		var b []byte
		if img.URI != nil {
			if prev, ok := inline[*img.URI]; ok {
				if img.BufferView != nil || kind != "" && kind != prev {
					return invalid()
				}
				formats[i] = prev
				continue
			}
			inlineHeaders++
			if inlineHeaders > maxInlineImageHeaders {
				return invalid()
			}
			declared, raw := dataURI(*img.URI)
			inline[*img.URI] = declared
			if img.BufferView != nil || kind != "" && kind != declared {
				return invalid()
			}
			kind, b = declared, raw
		} else {
			if !valid(img.BufferView, len(d.BufferViews)) {
				return invalid()
			}
			v := d.BufferViews[*img.BufferView]
			if v.Extensions.Mesh != nil || v.ByteStride.set {
				return invalid()
			}
			key := [3]uint32{uint32(*v.Buffer), v.ByteOffset, v.ByteLength}
			if previous, ok := seen[key]; ok {
				if kind != previous {
					return invalid()
				}
				formats[i] = kind
				continue
			}
			if d.Buffers[*v.Buffer].URI != nil {
				inlineHeaders++
				if inlineHeaders > maxInlineImageHeaders {
					return invalid()
				}
			}
			seen[key] = kind
			b = buffers[*v.Buffer][v.ByteOffset : uint64(v.ByteOffset)+uint64(v.ByteLength)]
		}
		formats[i] = kind
		size, issue := imageBytes(kind, b)
		if issue != nil {
			return issue
		}
		total += size
		if issue = limit(total, textures); issue != nil {
			return issue
		}
	}
	for _, t := range d.Textures {
		if !optional(t.Source, len(formats)) || !optional(t.Sampler, len(d.Samplers)) {
			return invalid()
		}
		for ext, want := range map[string]string{"KHR_texture_basisu": "image/ktx2", "EXT_texture_webp": "image/webp"} {
			if v, ok := t.Extensions[ext]; ok && (!valid(v.Source, len(formats)) || formats[*v.Source] != want) {
				return invalid()
			}
		}
	}
	return nil
}

func imageBytes(kind string, b []byte) (uint64, *Issue) {
	var w, h uint64
	switch kind {
	case "image/ktx2":
		return ktx(b)
	case "image/jpeg":
		var ok bool
		w, h, ok = jpegDimensions(b)
		if !ok {
			return 0, invalid()
		}
	case "image/png":
		if len(b) < 33 || string(b[:16]) != "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR" {
			return 0, invalid()
		}
		w, h = uint64(binary.BigEndian.Uint32(b[16:])), uint64(binary.BigEndian.Uint32(b[20:]))
	case "image/webp":
		if len(b) < 25 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" || u32(b[4:])+8 != uint64(len(b)) {
			return 0, invalid()
		}
		switch string(b[12:16]) {
		case "VP8X":
			if len(b) < 30 {
				return 0, invalid()
			}
			w, h = 1+(u32(b[24:])&0xffffff), 1+(u32(b[26:])>>8)
		case "VP8L":
			if b[20] != 0x2f {
				return 0, invalid()
			}
			w, h = 1+(u32(b[21:])&0x3fff), 1+((u32(b[21:])>>14)&0x3fff)
		case "VP8 ":
			if len(b) < 30 || string(b[23:26]) != "\x9d\x01\x2a" {
				return 0, invalid()
			}
			w, h = u32(b[26:])&0x3fff, (u32(b[26:])>>16)&0x3fff
		}
	}
	if w == 0 || h == 0 {
		return 0, invalid()
	}
	if issue := limit(max(w, h), dimension); issue != nil {
		return 0, issue
	}
	return w * h * 4, nil
}

// jpegDimensions parses ITU-T T.81 markers up to SOF0/SOF1/SOF2 without decoding pixels.
// Matches the TypeScript header scanner byte-for-byte.
func jpegDimensions(b []byte) (uint64, uint64, bool) {
	if len(b) < 10 || b[0] != 0xff || b[1] != 0xd8 {
		return 0, 0, false
	}
	for pos := 2; ; {
		if pos >= len(b) || b[pos] != 0xff {
			return 0, 0, false
		}
		for pos < len(b) && b[pos] == 0xff {
			pos++
		}
		if pos >= len(b) {
			return 0, 0, false
		}
		marker := b[pos]
		pos++
		switch {
		case marker == 0xc0 || marker == 0xc1 || marker == 0xc2:
		case marker == 0xc4 || marker == 0xdb || marker == 0xdd || (marker >= 0xe0 && marker <= 0xef) || marker == 0xfe:
		default:
			return 0, 0, false
		}
		if pos+2 > len(b) {
			return 0, 0, false
		}
		segLen := int(binary.BigEndian.Uint16(b[pos:]))
		if segLen < 2 || pos+segLen > len(b) {
			return 0, 0, false
		}
		if marker == 0xc0 || marker == 0xc1 || marker == 0xc2 {
			if segLen < 8 || b[pos+2] != 8 {
				return 0, 0, false
			}
			h := uint64(binary.BigEndian.Uint16(b[pos+3:]))
			w := uint64(binary.BigEndian.Uint16(b[pos+5:]))
			channels := int(b[pos+7])
			if (channels != 1 && channels != 3 && channels != 4) || segLen != 8+3*channels || w == 0 || h == 0 {
				return 0, 0, false
			}
			var seen [4]byte
			for i := 0; i < channels; i++ {
				base := pos + 8 + 3*i
				cid := b[base]
				for j := 0; j < i; j++ {
					if seen[j] == cid {
						return 0, 0, false
					}
				}
				seen[i] = cid
				hv := b[base+1]
				hf, vf := hv>>4, hv&0x0f
				tq := b[base+2]
				if hf < 1 || hf > 4 || vf < 1 || vf > 4 || tq > 3 {
					return 0, 0, false
				}
			}
			return w, h, true
		}
		pos += segLen
	}
}
