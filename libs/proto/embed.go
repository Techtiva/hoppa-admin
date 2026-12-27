package proto

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
)

// An installer EXE carries its configuration (server, enrollment token and
// agent settings, as JSON) appended after the program: the JSON, its length
// as 8 bytes little-endian, then EmbeddedConfigMagic. Windows ignores data
// after the image, so the program runs unchanged.

// EmbeddedConfigMagic ends an installer EXE with an embedded configuration.
const EmbeddedConfigMagic = "HOPPACFG"

const maxEmbeddedConfig = 1 << 20

// EmbedConfig returns exe with the configuration appended.
func EmbedConfig(exe, config []byte) []byte {
	out := make([]byte, 0, len(exe)+len(config)+16)
	out = append(out, exe...)
	out = append(out, config...)
	out = binary.LittleEndian.AppendUint64(out, uint64(len(config)))
	return append(out, EmbeddedConfigMagic...)
}

// ExtractConfig returns the configuration embedded in a file of the given
// size, or nil when there is none.
func ExtractConfig(r io.ReaderAt, size int64) ([]byte, error) {
	if size < 16 {
		return nil, nil
	}
	tail := make([]byte, 16)
	if _, err := r.ReadAt(tail, size-16); err != nil {
		return nil, err
	}
	if !bytes.Equal(tail[8:], []byte(EmbeddedConfigMagic)) {
		return nil, nil
	}
	n := binary.LittleEndian.Uint64(tail[:8])
	if n == 0 || n > maxEmbeddedConfig || int64(n) > size-16 {
		return nil, errors.New("damaged embedded configuration")
	}
	config := make([]byte, n)
	if _, err := r.ReadAt(config, size-16-int64(n)); err != nil {
		return nil, err
	}
	return config, nil
}
