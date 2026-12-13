package zk

import "encoding/binary"

const (
	// TCP framing: the 4 magic bytes are split into two little-endian uint16s
	// by the firmware SDK, followed by the length of the packet that follows.
	prefix1    uint16 = 0x5050 // bytes 50 50
	prefix2    uint16 = 0x7d82 // bytes 82 7D
	headerSize        = 8      // command, checksum, session, reply
	// The reply id is a sequence number the device echoes back. It must change
	// on every request: firmware on the BRC/ZMM220 platform answers a repeated
	// id with an empty ACK_OK instead of the data, which looks exactly like a
	// device with no users. pyzk increments it from 0, and so do we.
	firstReplyID uint16 = 0
	maxPacket           = 32 << 20
)

// packet is the 8-byte header plus payload. The magic prefix and length are
// added only on the wire.
type packet struct {
	cmd     uint16
	session uint16
	reply   uint16
	payload []byte
}

// checksum is CreateChecksum from the device SDK: sum of little-endian 16-bit
// words over header+payload with the checksum field zeroed, carry folded once,
// then one's complement. Verified against pyzk for the connect packet (0xFC18).
func checksum(b []byte) uint16 {
	var sum uint32
	i := 0
	for ; i+1 < len(b); i += 2 {
		sum += uint32(b[i]) | uint32(b[i+1])<<8
	}
	if i < len(b) {
		sum += uint32(b[i])
	}
	sum = (sum & 0xffff) + (sum >> 16)
	return ^uint16(sum)
}

func (p packet) marshal() []byte {
	b := make([]byte, headerSize+len(p.payload))
	binary.LittleEndian.PutUint16(b[0:], p.cmd)
	binary.LittleEndian.PutUint16(b[4:], p.session)
	binary.LittleEndian.PutUint16(b[6:], p.reply)
	copy(b[8:], p.payload)
	binary.LittleEndian.PutUint16(b[2:], checksum(b))
	return b
}

func tcpTop(inner []byte) []byte {
	out := make([]byte, 8+len(inner))
	binary.LittleEndian.PutUint16(out[0:], prefix1)
	binary.LittleEndian.PutUint16(out[2:], prefix2)
	binary.LittleEndian.PutUint32(out[4:], uint32(len(inner)))
	copy(out[8:], inner)
	return out
}

func parseInner(buf []byte) packet {
	return packet{
		cmd:     binary.LittleEndian.Uint16(buf[0:]),
		session: binary.LittleEndian.Uint16(buf[4:]),
		reply:   binary.LittleEndian.Uint16(buf[6:]),
		payload: buf[headerSize:],
	}
}
