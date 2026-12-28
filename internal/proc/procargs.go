package proc

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// parseProcArgs reads macOS's kern.procargs2: the argument count, the
// executable's path, the arguments, then the environment up to an empty
// string.
func parseProcArgs(b []byte) (args, env []string, err error) {
	if len(b) < 4 {
		return nil, nil, errors.New("procargs: short buffer")
	}
	argc := int(binary.LittleEndian.Uint32(b))
	b = b[4:]
	end := bytes.IndexByte(b, 0)
	if end < 0 {
		return nil, nil, errors.New("procargs: missing exec path")
	}
	b = bytes.TrimLeft(b[end:], "\x00")
	args = make([]string, 0, min(argc, len(b)))
	for len(b) > 0 {
		end := bytes.IndexByte(b, 0)
		if end < 0 {
			end = len(b)
		}
		s := string(b[:end])
		b = b[min(end+1, len(b)):]
		switch {
		case len(args) < argc:
			args = append(args, s)
		case s == "":
			return args, env, nil
		default:
			env = append(env, s)
		}
	}
	return args, env, nil
}
