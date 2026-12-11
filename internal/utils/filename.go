package utils

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// MaxFileNameBytes is the longest single path component common filesystems
// accept (ext4, XFS, Btrfs, tmpfs). Names served by the mount may be longer,
// because FUSE does not apply this limit.
const MaxFileNameBytes = 255

// maxExtensionBytes fits the longest extensions in use (".m2ts"), dot included.
const maxExtensionBytes = 5

// ShortenFileName returns name unchanged when it fits in maxBytes. Otherwise it
// drops the end of the stem and appends a hash of the full name, so the result
// is stable and two names that differ only in the dropped part stay distinct.
// The extension is kept. The hash is written the way anime releases write their
// CRC ("[1A2B3C4D]"), which Sonarr and Radarr ignore when parsing a name.
func ShortenFileName(name string, maxBytes int) string {
	if len(name) <= maxBytes {
		return name
	}

	// Release names contain dots, so text after the last one only counts as an
	// extension when it is as short as a real one.
	ext := filepath.Ext(name)
	if len(ext) > maxExtensionBytes {
		ext = ""
	}
	stem := strings.TrimSuffix(name, ext)

	sum := sha256.Sum256([]byte(name))
	suffix := " [" + strings.ToUpper(hex.EncodeToString(sum[:4])) + "]" + ext

	cut := max(maxBytes-len(suffix), 0)
	for cut > 0 && !utf8.RuneStart(stem[cut]) {
		cut--
	}
	return strings.TrimRight(stem[:cut], " .") + suffix
}

// ShortenPathBase applies ShortenFileName to the last component of path.
func ShortenPathBase(path string, maxBytes int) string {
	base := filepath.Base(path)
	if len(base) <= maxBytes {
		return path
	}
	return filepath.Join(filepath.Dir(path), ShortenFileName(base, maxBytes))
}
