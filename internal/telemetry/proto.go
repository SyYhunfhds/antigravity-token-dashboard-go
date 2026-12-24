package telemetry

// WireField represents a decoded protobuf wire field without compiled .proto stubs.
type WireField struct {
	Number   int
	WireType string // "varint", "fixed64", "bytes", "fixed32"
	Varint   uint64
	Bytes    []byte
}

// ParseWireFields decodes a raw protobuf byte stream into wire fields.
func ParseWireFields(b []byte) []WireField {
	var fields []WireField
	i := 0
	n := len(b)

	for i < n {
		var key uint64
		var shift uint
		for {
			if i >= n {
				return fields
			}
			by := b[i]
			i++
			key |= uint64(by&0x7F) << shift
			shift += 7
			if by&0x80 == 0 {
				break
			}
			if shift >= 64 {
				return fields
			}
		}

		fieldNum := int(key >> 3)
		wireType := key & 0x7

		switch wireType {
		case 0: // Varint
			var val uint64
			shift = 0
			for {
				if i >= n {
					return fields
				}
				by := b[i]
				i++
				val |= uint64(by&0x7F) << shift
				shift += 7
				if by&0x80 == 0 {
					break
				}
				if shift >= 64 {
					return fields
				}
			}
			fields = append(fields, WireField{Number: fieldNum, WireType: "varint", Varint: val})

		case 1: // 64-bit
			if i+8 > n {
				return fields
			}
			val := b[i : i+8]
			i += 8
			fields = append(fields, WireField{Number: fieldNum, WireType: "fixed64", Bytes: val})

		case 2: // Length-delimited
			var strLen uint64
			shift = 0
			for {
				if i >= n {
					return fields
				}
				by := b[i]
				i++
				strLen |= uint64(by&0x7F) << shift
				shift += 7
				if by&0x80 == 0 {
					break
				}
				if shift >= 64 {
					return fields
				}
			}
			if strLen > uint64(n-i) {
				return fields
			}
			val := b[i : i+int(strLen)]
			i += int(strLen)
			fields = append(fields, WireField{Number: fieldNum, WireType: "bytes", Bytes: val})

		case 5: // 32-bit
			if i+4 > n {
				return fields
			}
			val := b[i : i+4]
			i += 4
			fields = append(fields, WireField{Number: fieldNum, WireType: "fixed32", Bytes: val})

		default:
			return fields
		}
	}

	return fields
}
