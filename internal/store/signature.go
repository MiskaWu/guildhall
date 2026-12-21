package store

import "strings"

// A version's search signature answers, without reading its text, "can this
// ASCII term occur in it": a bitmap of every three-byte window of
// versions.hay, one bit per window (a Bloom filter with one hash function).
// A term of three bytes or more occurs in a version only if the bit of each of
// its windows is set, so the test never says no to a version that holds the
// term: that is all a candidate filter has to promise. It may say yes to one
// that does not (a false positive); the Library decides.
//
// Why not an index over all versions: any index that is searched for the
// term, then checked against the versions it names, reads the text of
// versions the viewer may not see, and how long that takes tells the viewer
// what those texts hold. The signature is tested only for versions a visible
// sharing pins (see candidateCond), and it is small and the same size for the
// same text length, so even that does not depend on what the text says.
//
// Layout: the bitmap has 1<<k bits, k from the length of hay (the text length
// rounded up to a power of two, between sigMinBits and sigMaxBits), stored as
// bytea, bit n at byte n/8, bit n%8 counted from the least significant:
// PostgreSQL's get_bit(sig, n). The bit of a window is its hash mod the size
// of the bitmap, which the query computes from the length of the bytea, so
// signatures of different sizes live in one column.
const (
	sigMinBits = 1 << 12 // 512 bytes
	sigMaxBits = 1 << 24 // 2 MiB: a text of 16 MiB or more saturates it
)

// normalize is versions.hay in Go (migration 0003): A-Z lower-cased and the
// four non-ASCII runes whose case folding reaches an ASCII letter replaced by
// that letter. A test holds it to the database's own column.
func normalize(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z':
			b.WriteByte(byte(r) + 'a' - 'A')
		case r == 0x130 || r == 0x131:
			b.WriteByte('i')
		case r == 0x17F:
			b.WriteByte('s')
		case r == 0x212A:
			b.WriteByte('k')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// hayOf is the text a version's search signature is made of: what the hay
// column holds for it.
func hayOf(doc, title, author, name, body string) string {
	return normalize(doc + " " + title + " " + author + " " + name + " " + body)
}

// windowHash is the 32-bit hash of the three bytes at a window.
func windowHash(a, b, c byte) uint32 {
	h := uint32(a) | uint32(b)<<8 | uint32(c)<<16
	h ^= h >> 16
	h *= 0x85ebca6b
	h ^= h >> 13
	h *= 0xc2b2ae35
	h ^= h >> 16
	return h
}

// signature is the bitmap of hay.
func signature(hay string) []byte {
	bits := sigMinBits
	for bits < len(hay) && bits < sigMaxBits {
		bits <<= 1
	}
	sig := make([]byte, bits/8)
	mask := uint32(bits - 1)
	for i := 0; i+2 < len(hay); i++ {
		n := windowHash(hay[i], hay[i+1], hay[i+2]) & mask
		sig[n>>3] |= 1 << (n & 7)
	}
	return sig
}

// windowHashes are the hashes of the distinct three-byte windows of term, for
// the query to look up in each signature; none for a term shorter than three
// bytes, which has no window and is tested against the text itself.
func windowHashes(term string) []int64 {
	var out []int64
	seen := map[uint32]bool{}
	for i := 0; i+2 < len(term); i++ {
		h := windowHash(term[i], term[i+1], term[i+2])
		if !seen[h] {
			seen[h] = true
			out = append(out, int64(h))
		}
	}
	return out
}
