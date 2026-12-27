package media

import (
	"encoding/binary"
	"errors"
	"strings"
)

const (
	unityDataMIME     = "application/x-unity-web-data"
	unityMagic        = "UnityWebData1.0\x00"
	unityExportAdvice = "expected an uncompressed UnityWebData1.0 archive. Set Compression Format to Disabled in Unity Web Publishing Settings and export again"
)

func compressedUnityData(name string) bool {
	name = strings.ToLower(name)
	return strings.HasSuffix(name, ".data.gz") || strings.HasSuffix(name, ".data.br") || strings.HasSuffix(name, ".data.unityweb")
}

// Validate the complete directory, without extracting names or payloads.
// Offsets and lengths are unsigned little-endian fields. Widen before arithmetic.
func validateUnityData(data []byte) error {
	invalid := errors.New(unityExportAdvice)
	if len(data) < 20 || string(data[:16]) != unityMagic {
		return invalid
	}
	u32 := func(b []byte) uint64 { return uint64(binary.LittleEndian.Uint32(b)) }
	end := u32(data[16:])
	total := uint64(len(data))
	if end <= 20 || end > total {
		return invalid
	}
	for dir := data[20:end]; len(dir) > 0; {
		if len(dir) < 12 {
			return invalid
		}
		offset, length, name := u32(dir), u32(dir[4:]), u32(dir[8:])
		if name == 0 || name > uint64(len(dir)-12) || offset < end || offset+length > total {
			return invalid
		}
		dir = dir[12+name:]
	}
	return nil
}
