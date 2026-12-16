package models

import (
	"crypto/rand"
	"encoding/binary"
	"sync"
	"time"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/regexpx"
)

// ErrInvalidID is returned when an identifier is not a canonical ULID.
// ErrInvalidID 在标识符不是规范 ULID 时返回。
var ErrInvalidID = errs.New("invalid rule id | 无效的规则 ID")

const (
	// ulidLength is the fixed length of a canonical ULID. | ulidLength 是规范 ULID 的固定长度。
	ulidLength = 26
	// ulidTimeChars is the number of Crockford base32 chars used by the 48-bit timestamp. | ulidTimeChars 是 48 位时间戳使用的 Crockford base32 字符数。
	ulidTimeChars = 10
	// ulidRandomBytes is the number of random bytes in a ULID. | ulidRandomBytes 是 ULID 中的随机字节数。
	ulidRandomBytes = 10
)

// crockford is the Crockford base32 alphabet used by ULID. | crockford 是 ULID 使用的 Crockford base32 字母表。
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

var (
	// idMu serializes monotonic ULID generation. | idMu 串行化单调 ULID 生成。
	idMu sync.Mutex
	// lastMillis is the timestamp of the most recently generated ULID. | lastMillis 是最近生成 ULID 的时间戳。
	lastMillis int64
	// lastRandom is the random component of the most recently generated ULID. | lastRandom 是最近生成 ULID 的随机部分。
	lastRandom [ulidRandomBytes]byte
	// idPattern validates canonical ULID text. | idPattern 校验规范 ULID 文本。
	idPattern = regexpx.MustCompile(`^[0-9A-HJKMNP-TV-Z]{26}$`)
)

// NewID returns a monotonic ULID.
// NewID 返回单调 ULID。
//
// The first 48 bits are the Unix millisecond timestamp and the remaining 80 bits are
// crypto/rand output; multiple IDs generated in the same millisecond increment the
// random component so lexical order matches creation order.
// 前 48 位是 Unix 毫秒时间戳，其余 80 位来自 crypto/rand；同一毫秒内生成多个 ID 时
// 递增随机分量，使字典序与创建顺序一致。
func NewID() string {
	idMu.Lock()
	defer idMu.Unlock()

	now := time.Now().UnixMilli()
	if now > lastMillis {
		// A new millisecond reseeds the random component. | 进入新的毫秒时重新播种随机分量。
		if _, err := rand.Read(lastRandom[:]); err != nil {
			// crypto/rand failure is effectively unrecoverable; seed from the clock so the
			// process still produces unique, well-formed IDs. | crypto/rand 失败基本不可恢复；
			// 用时钟播种以保证进程仍能生成唯一且格式正确的 ID。
			seedRandom(&lastRandom, now)
		}
		lastMillis = now
	} else {
		// Same millisecond or clock rollback: increment the random component and keep the
		// last timestamp so lexical order remains monotonic. | 同一毫秒或时钟回拨：递增随机分量
		// 并保留最近时间戳，使字典序保持单调。
		incrementRandom(&lastRandom)
		now = lastMillis
	}

	var out [ulidLength]byte
	// Encode the 48-bit timestamp into ten Crockford base32 chars. | 把 48 位时间戳编码为十个 Crockford base32 字符。
	ts := uint64(now)
	for i := ulidTimeChars - 1; i >= 0; i-- {
		out[i] = crockford[ts&0x1f]
		ts >>= 5
	}
	// Encode the 80-bit random component into sixteen chars. | 把 80 位随机分量编码为十六个字符。
	var acc uint64
	bits := 0
	pos := ulidTimeChars
	for _, b := range lastRandom {
		acc = acc<<8 | uint64(b)
		bits += 8
		for bits >= 5 {
			bits -= 5
			out[pos] = crockford[(acc>>uint(bits))&0x1f]
			pos++
		}
	}
	return string(out[:])
}

// ValidID reports whether id is a canonical 26-character ULID.
// ValidID 报告 id 是否为规范 26 字符 ULID。
func ValidID(id string) bool {
	return len(id) == ulidLength && idPattern.MatchString(id)
}

// ParseID validates and returns id.
// ParseID 校验并返回 id。
func ParseID(id string) (string, error) {
	if !ValidID(id) {
		return "", errs.Detail(ErrInvalidID, "%q | %q", id, id)
	}
	return id, nil
}

// incrementRandom adds one to the big-endian random component.
// incrementRandom 对大端随机分量加一。
func incrementRandom(r *[ulidRandomBytes]byte) {
	for i := len(r) - 1; i >= 0; i-- {
		r[i]++
		if r[i] != 0 {
			return
		}
	}
	// Overflow means the caller generated 2^80 IDs in one millisecond; reseed. | 溢出表示同一毫秒内
	// 生成了 2^80 个 ID；重新播种。
	seedRandom(r, time.Now().UnixNano())
}

// seedRandom fills r deterministically from a seed when crypto/rand is unavailable.
// seedRandom 在 crypto/rand 不可用时用种子确定性地填充 r。
func seedRandom(r *[ulidRandomBytes]byte, seed int64) {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(seed))
	for i := range r {
		r[i] = buf[i%len(buf)] ^ byte(i*31)
	}
}
