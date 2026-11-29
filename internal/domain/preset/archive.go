package preset

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"strings"
)

// MaxArchiveEntries is the most entries a preset zip may hold.
const MaxArchiveEntries = 10000

const (
	eocdSignature       = 0x06054b50
	centralSignature    = 0x02014b50
	localSignature      = 0x04034b50
	descriptorSignature = 0x08074b50
	eocdLen             = 22
	centralHeaderLen    = 46
	localHeaderLen      = 30
	maxCommentLen       = 0xFFFF
	descriptorLen       = 12
	signedDescriptorLen = 16
	descriptorFlag      = 0x8
	zip64Marker16       = 0xFFFF
	zip64Marker32       = 0xFFFFFFFF
)

type archiveEntry struct {
	offset     int64
	end        int64
	descriptor bool
}

// ValidateArchive checks that r is a single-disk, non-zip64 zip whose entries cover the bytes before the central directory with no gap.
// It reads only headers and never decompresses. A rejected archive gives an error that wraps ErrInvalidFile.
func ValidateArchive(r io.ReaderAt, size int64) error {
	eocdPos, eocd, err := findEOCD(r, size)
	if err != nil {
		return err
	}
	diskEntries, total := le16(eocd[8:]), le16(eocd[10:])
	dirSize, dirStart := int64(le32(eocd[12:])), int64(le32(eocd[16:]))
	switch {
	case diskEntries == zip64Marker16 || total == zip64Marker16 || dirSize == zip64Marker32 || dirStart == zip64Marker32:
		return invalidArchive("zip64 archives are not accepted")
	case le16(eocd[4:]) != 0 || le16(eocd[6:]) != 0 || diskEntries != total:
		return invalidArchive("multi-disk archives are not accepted")
	case total == 0:
		return invalidArchive("archive has no entries")
	case int(total) > MaxArchiveEntries:
		return invalidArchive("archive has more than %d entries", MaxArchiveEntries)
	case dirStart+dirSize != eocdPos:
		return invalidArchive("central directory does not end at the end record")
	}
	entries, err := readCentralDirectory(r, dirStart, eocdPos, int(total))
	if err != nil {
		return err
	}
	return checkContiguous(r, entries, dirStart)
}

// Why: like archive/zip, take the last signature whose comment fits in the file, so every reader agrees on the end record.
func findEOCD(r io.ReaderAt, size int64) (int64, []byte, error) {
	if size < eocdLen {
		return 0, nil, invalidArchive("file is shorter than an end record")
	}
	start := max(0, size-eocdLen-maxCommentLen)
	buf := make([]byte, size-start)
	if err := readAt(r, buf, start); err != nil {
		return 0, nil, err
	}
	for i := len(buf) - eocdLen; i >= 0; i-- {
		if le32(buf[i:]) != eocdSignature {
			continue
		}
		if i+eocdLen+int(le16(buf[i+20:])) > len(buf) {
			continue
		}
		return start + int64(i), buf[i : i+eocdLen], nil
	}
	return 0, nil, invalidArchive("no end of central directory record")
}

func readCentralDirectory(r io.ReaderAt, dirStart, dirEnd int64, total int) ([]archiveEntry, error) {
	entries := make([]archiveEntry, 0, total)
	hdr := make([]byte, centralHeaderLen)
	var name []byte
	for pos := dirStart; pos < dirEnd; {
		if len(entries) == total {
			return nil, invalidArchive("central directory has more entries than the end record")
		}
		if pos+centralHeaderLen > dirEnd {
			return nil, invalidArchive("central header crosses the directory end")
		}
		if err := readAt(r, hdr, pos); err != nil {
			return nil, err
		}
		if le32(hdr) != centralSignature {
			return nil, invalidArchive("bad central header signature at %d", pos)
		}
		csize, usize, localOff := le32(hdr[20:]), le32(hdr[24:]), le32(hdr[42:])
		if csize == zip64Marker32 || usize == zip64Marker32 || localOff == zip64Marker32 || le16(hdr[34:]) == zip64Marker16 {
			return nil, invalidArchive("zip64 entries are not accepted")
		}
		if le16(hdr[34:]) != 0 {
			return nil, invalidArchive("multi-disk entries are not accepted")
		}
		nameLen := int(le16(hdr[28:]))
		next := pos + centralHeaderLen + int64(nameLen) + int64(le16(hdr[30:])) + int64(le16(hdr[32:]))
		if next > dirEnd {
			return nil, invalidArchive("central header crosses the directory end")
		}
		name = slices.Grow(name[:0], nameLen)[:nameLen]
		if err := readAt(r, name, pos+centralHeaderLen); err != nil {
			return nil, err
		}
		if err := checkEntryName(name); err != nil {
			return nil, err
		}
		entry, err := readLocalHeader(r, int64(localOff), name, dirStart)
		if err != nil {
			return nil, err
		}
		entry.end += int64(csize)
		entry.descriptor = le16(hdr[8:])&descriptorFlag != 0
		entries = append(entries, entry)
		pos = next
	}
	if len(entries) != total {
		return nil, invalidArchive("end record counts %d entries but the directory has %d", total, len(entries))
	}
	return entries, nil
}

func readLocalHeader(r io.ReaderAt, off int64, centralName []byte, dirStart int64) (archiveEntry, error) {
	if off+localHeaderLen > dirStart {
		return archiveEntry{}, invalidArchive("local header at %d is not before the central directory", off)
	}
	hdr := make([]byte, localHeaderLen)
	if err := readAt(r, hdr, off); err != nil {
		return archiveEntry{}, err
	}
	if le32(hdr) != localSignature {
		return archiveEntry{}, invalidArchive("bad local header signature at %d", off)
	}
	nameLen := int(le16(hdr[26:]))
	dataStart := off + localHeaderLen + int64(nameLen) + int64(le16(hdr[28:]))
	if dataStart > dirStart {
		return archiveEntry{}, invalidArchive("local header at %d crosses the central directory", off)
	}
	if nameLen != len(centralName) {
		return archiveEntry{}, invalidArchive("local name at %d differs from the central name", off)
	}
	localName := make([]byte, nameLen)
	if err := readAt(r, localName, off+localHeaderLen); err != nil {
		return archiveEntry{}, err
	}
	if !bytes.Equal(localName, centralName) {
		return archiveEntry{}, invalidArchive("local name at %d differs from the central name", off)
	}
	return archiveEntry{offset: off, end: dataStart}, nil
}

// Why: a gap or an overlap can hide an entry that streaming extractors see but the central directory does not list.
func checkContiguous(r io.ReaderAt, entries []archiveEntry, dirStart int64) error {
	slices.SortFunc(entries, func(a, b archiveEntry) int { return cmp.Compare(a.offset, b.offset) })
	pos := int64(0)
	sig := make([]byte, 4)
	for i, e := range entries {
		if e.offset != pos {
			return invalidArchive("entry data is not contiguous at %d", pos)
		}
		pos = e.end
		if !e.descriptor {
			continue
		}
		boundary := dirStart
		if i+1 < len(entries) {
			boundary = entries[i+1].offset
		}
		switch boundary - pos {
		case descriptorLen:
		case signedDescriptorLen:
			if err := readAt(r, sig, pos); err != nil {
				return err
			}
			if le32(sig) != descriptorSignature {
				return invalidArchive("bad data descriptor at %d", pos)
			}
		default:
			return invalidArchive("data descriptor at %d has a wrong size", pos)
		}
		pos = boundary
	}
	if pos != dirStart {
		return invalidArchive("bytes between the last entry and the central directory")
	}
	return nil
}

func checkEntryName(raw []byte) error {
	if len(raw) == 0 || bytes.IndexByte(raw, 0) >= 0 {
		return invalidArchive("entry name is empty or has a NUL byte")
	}
	name := strings.ReplaceAll(string(raw), `\`, "/")
	if strings.HasPrefix(name, "/") || (len(name) >= 2 && isASCIILetter(name[0]) && name[1] == ':') {
		return invalidArchive("entry name %q is absolute", name)
	}
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return invalidArchive("entry name %q leaves the archive folder", name)
		}
	}
	return nil
}

func isASCIILetter(c byte) bool {
	return ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z')
}

func readAt(r io.ReaderAt, buf []byte, off int64) error {
	n, err := r.ReadAt(buf, off)
	if n == len(buf) {
		return nil
	}
	return fmt.Errorf("read archive at %d: %w", off, err)
}

func invalidArchive(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalidFile}, args...)...)
}

func le16(b []byte) uint16 { return binary.LittleEndian.Uint16(b) }

func le32(b []byte) uint32 { return binary.LittleEndian.Uint32(b) }
