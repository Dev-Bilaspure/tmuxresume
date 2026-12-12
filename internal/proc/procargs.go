package proc

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// parseProcArgs reads macOS's kern.procargs2: the argument count, the
// executable's path, then the arguments.
func parseProcArgs(b []byte) ([]string, error) {
	if len(b) < 4 {
		return nil, errors.New("procargs: short buffer")
	}
	argc := int(binary.LittleEndian.Uint32(b))
	b = b[4:]
	end := bytes.IndexByte(b, 0)
	if end < 0 {
		return nil, errors.New("procargs: missing exec path")
	}
	b = bytes.TrimLeft(b[end:], "\x00")
	args := make([]string, 0, min(argc, len(b)))
	for len(args) < argc && len(b) > 0 {
		end := bytes.IndexByte(b, 0)
		if end < 0 {
			end = len(b)
		}
		args = append(args, string(b[:end]))
		b = b[min(end+1, len(b)):]
	}
	return args, nil
}
