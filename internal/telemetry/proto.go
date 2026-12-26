package telemetry

// WireKind identifies a protobuf wire type without heap string comparisons.
type WireKind uint8

const (
	WireVarint WireKind = iota + 1
	WireFixed64
	WireBytes
	WireFixed32
)

type wireMask byte

const (
	maskPayload wireMask = 0x7F
	maskMore    wireMask = 0x80
)

type wireShift uint

const (
	shiftStep  wireShift = 7
	shiftLimit wireShift = 64
	shiftField wireShift = 3
)

type wireCode uint64

const (
	codeMask    wireCode = 0x7
	codeVarint  wireCode = 0
	codeFixed64 wireCode = 1
	codeBytes   wireCode = 2
	codeFixed32 wireCode = 5
)

type fixedSize int

const (
	sizeFixed64 fixedSize = 8
	sizeFixed32 fixedSize = 4
	initFields  fixedSize = 12
)

// WireField represents a decoded protobuf wire field without compiled .proto stubs.
type WireField struct {
	Number int
	Kind   WireKind
	Varint uint64
	Bytes  []byte
}

// ScanWireFields streams decoded protobuf wire fields to fn without allocating a slice.
func ScanWireFields(b []byte, fn func(WireField) bool) {
	var (
		idx   = 0
		total = len(b)
	)

	for idx < total {
		var (
			key   uint64
			shift wireShift
		)
		for {
			if idx >= total {
				return
			}
			var (
				by = b[idx]
			)
			idx++
			key |= uint64(by&byte(maskPayload)) << shift
			shift += shiftStep
			if by&byte(maskMore) == 0 {
				break
			}
			if shift >= shiftLimit {
				return
			}
		}

		var (
			fieldNum = int(key >> shiftField)
			wireType = wireCode(key & uint64(codeMask))
		)

		switch wireType {
		case codeVarint:
			var (
				val uint64
			)
			shift = 0
			for {
				if idx >= total {
					return
				}
				var (
					by = b[idx]
				)
				idx++
				val |= uint64(by&byte(maskPayload)) << shift
				shift += shiftStep
				if by&byte(maskMore) == 0 {
					break
				}
				if shift >= shiftLimit {
					return
				}
			}
			if !fn(WireField{Number: fieldNum, Kind: WireVarint, Varint: val}) {
				return
			}

		case codeFixed64:
			if idx+int(sizeFixed64) > total {
				return
			}
			var (
				val = b[idx : idx+int(sizeFixed64)]
			)
			idx += int(sizeFixed64)
			if !fn(WireField{Number: fieldNum, Kind: WireFixed64, Bytes: val}) {
				return
			}

		case codeBytes:
			var (
				strLen uint64
			)
			shift = 0
			for {
				if idx >= total {
					return
				}
				var (
					by = b[idx]
				)
				idx++
				strLen |= uint64(by&byte(maskPayload)) << shift
				shift += shiftStep
				if by&byte(maskMore) == 0 {
					break
				}
				if shift >= shiftLimit {
					return
				}
			}
			if strLen > uint64(total-idx) {
				return
			}
			var (
				val = b[idx : idx+int(strLen)]
			)
			idx += int(strLen)
			if !fn(WireField{Number: fieldNum, Kind: WireBytes, Bytes: val}) {
				return
			}

		case codeFixed32:
			if idx+int(sizeFixed32) > total {
				return
			}
			var (
				val = b[idx : idx+int(sizeFixed32)]
			)
			idx += int(sizeFixed32)
			if !fn(WireField{Number: fieldNum, Kind: WireFixed32, Bytes: val}) {
				return
			}

		default:
			return
		}
	}
}

// ParseWireFields decodes a raw protobuf byte stream into wire fields.
func ParseWireFields(b []byte) []WireField {
	var (
		fields = make([]WireField, 0, int(initFields))
	)
	ScanWireFields(b, func(f WireField) bool {
		fields = append(fields, f)
		return true
	})
	return fields
}
