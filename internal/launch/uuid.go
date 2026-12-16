package launch

import (
	"crypto/md5"
	"fmt"
)

// OfflineUUID computes the Java UUID.nameUUIDFromBytes("OfflinePlayer:" + name) UUID.
func OfflineUUID(name string) string {
	b := md5.Sum([]byte("OfflinePlayer:" + name))
	b[6] = (b[6] & 0x0f) | 0x30
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
