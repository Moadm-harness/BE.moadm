package preset_test

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"strings"
	"testing"
	"time"

	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
)

// rawEntry is one stored (uncompressed) zip entry for rawZip.
type rawEntry struct {
	name       string
	localName  *string
	data       []byte
	descriptor int // 0, 12 (no signature) or 16 (with signature)
	localSig   uint32
	localExtra []byte
	offset     *uint32
	csize      *uint32
	diskStart  uint16
}

// rawZip builds zip bytes by hand so a test can break exactly one structure.
type rawZip struct {
	prefix       []byte
	entries      []rawEntry
	after        map[int][]byte
	comment      []byte
	disk         uint16
	dirDisk      uint16
	diskEntries  *uint16
	totalEntries *uint16
	dirSize      *uint32
	dirOffset    *uint32
	centralSig   *uint32
}

func u16(v uint16) *uint16 { return &v }
func u32(v uint32) *uint32 { return &v }
func str(v string) *string { return &v }

func (z rawZip) build() []byte {
	le := binary.LittleEndian
	buf := append([]byte{}, z.prefix...)
	offsets := make([]uint32, len(z.entries))
	for i, e := range z.entries {
		offsets[i] = uint32(len(buf))
		local := e.name
		if e.localName != nil {
			local = *e.localName
		}
		sig := uint32(0x04034b50)
		if e.localSig != 0 {
			sig = e.localSig
		}
		var flags uint16
		crc, size := crc32.ChecksumIEEE(e.data), uint32(len(e.data))
		hdrCRC, hdrSize := crc, size
		if e.descriptor != 0 {
			flags = 0x8
			hdrCRC, hdrSize = 0, 0
		}
		buf = le.AppendUint32(buf, sig)
		buf = le.AppendUint16(buf, 20)
		buf = le.AppendUint16(buf, flags)
		buf = le.AppendUint16(buf, 0)
		buf = le.AppendUint32(buf, 0)
		buf = le.AppendUint32(buf, hdrCRC)
		buf = le.AppendUint32(buf, hdrSize)
		buf = le.AppendUint32(buf, hdrSize)
		buf = le.AppendUint16(buf, uint16(len(local)))
		buf = le.AppendUint16(buf, uint16(len(e.localExtra)))
		buf = append(buf, local...)
		buf = append(buf, e.localExtra...)
		buf = append(buf, e.data...)
		switch e.descriptor {
		case 16:
			buf = le.AppendUint32(buf, 0x08074b50)
			fallthrough
		case 12:
			buf = le.AppendUint32(buf, crc)
			buf = le.AppendUint32(buf, size)
			buf = le.AppendUint32(buf, size)
		case 0:
		default:
			buf = append(buf, make([]byte, e.descriptor)...)
		}
		buf = append(buf, z.after[i]...)
	}
	dirStart := uint32(len(buf))
	for i, e := range z.entries {
		sig := uint32(0x02014b50)
		if z.centralSig != nil && i == len(z.entries)-1 {
			sig = *z.centralSig
		}
		var flags uint16
		if e.descriptor != 0 {
			flags = 0x8
		}
		size := uint32(len(e.data))
		if e.csize != nil {
			size = *e.csize
		}
		off := offsets[i]
		if e.offset != nil {
			off = *e.offset
		}
		buf = le.AppendUint32(buf, sig)
		buf = le.AppendUint16(buf, 20)
		buf = le.AppendUint16(buf, 20)
		buf = le.AppendUint16(buf, flags)
		buf = le.AppendUint16(buf, 0)
		buf = le.AppendUint32(buf, 0)
		buf = le.AppendUint32(buf, crc32.ChecksumIEEE(e.data))
		buf = le.AppendUint32(buf, size)
		buf = le.AppendUint32(buf, size)
		buf = le.AppendUint16(buf, uint16(len(e.name)))
		buf = le.AppendUint16(buf, 0)
		buf = le.AppendUint16(buf, 0)
		buf = le.AppendUint16(buf, e.diskStart)
		buf = le.AppendUint16(buf, 0)
		buf = le.AppendUint32(buf, 0)
		buf = le.AppendUint32(buf, off)
		buf = append(buf, e.name...)
	}
	dirSize := uint32(len(buf)) - dirStart
	n := uint16(len(z.entries))
	pick16 := func(p *uint16, v uint16) uint16 {
		if p != nil {
			return *p
		}
		return v
	}
	pick32 := func(p *uint32, v uint32) uint32 {
		if p != nil {
			return *p
		}
		return v
	}
	buf = le.AppendUint32(buf, 0x06054b50)
	buf = le.AppendUint16(buf, z.disk)
	buf = le.AppendUint16(buf, z.dirDisk)
	buf = le.AppendUint16(buf, pick16(z.diskEntries, n))
	buf = le.AppendUint16(buf, pick16(z.totalEntries, n))
	buf = le.AppendUint32(buf, pick32(z.dirSize, dirSize))
	buf = le.AppendUint32(buf, pick32(z.dirOffset, dirStart))
	buf = le.AppendUint16(buf, uint16(len(z.comment)))
	return append(buf, z.comment...)
}

func twoEntries() []rawEntry {
	return []rawEntry{{name: "a.txt", data: []byte("first")}, {name: "b.txt", data: []byte("second")}}
}

type goEntry struct {
	header zip.FileHeader
	data   string
}

func goZip(t *testing.T, comment string, entries ...goEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range entries {
		h := e.header
		f, err := w.CreateHeader(&h)
		if err != nil {
			t.Fatalf("zip create %s: %v", h.Name, err)
		}
		if _, err := f.Write([]byte(e.data)); err != nil {
			t.Fatalf("zip write %s: %v", h.Name, err)
		}
	}
	if comment != "" {
		if err := w.SetComment(comment); err != nil {
			t.Fatalf("zip comment: %v", err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func deflated(name, data string) goEntry {
	return goEntry{header: zip.FileHeader{Name: name, Method: zip.Deflate}, data: data}
}

func validate(data []byte) error {
	return preset.ValidateArchive(bytes.NewReader(data), int64(len(data)))
}

func expectAccepted(t *testing.T, data []byte) {
	t.Helper()
	if err := validate(data); err != nil {
		t.Fatalf("ValidateArchive rejected a valid zip: %v", err)
	}
}

func expectRejected(t *testing.T, data []byte) {
	t.Helper()
	err := validate(data)
	if !errors.Is(err, preset.ErrInvalidFile) {
		t.Fatalf("ValidateArchive error = %v, want ErrInvalidFile", err)
	}
}

func TestValidateArchive_GoWriterZip(t *testing.T) {
	expectAccepted(t, goZip(t, "", deflated("README.md", "hello"), deflated("rules/main.md", strings.Repeat("rule ", 200))))
}

func TestValidateArchive_GoWriterVariants(t *testing.T) {
	cases := map[string][]byte{
		"stored_entry":   goZip(t, "", goEntry{header: zip.FileHeader{Name: "big.bin", Method: zip.Store}, data: strings.Repeat("x", 4096)}),
		"modified_extra": goZip(t, "", goEntry{header: zip.FileHeader{Name: "a.md", Method: zip.Deflate, Modified: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}, data: "a"}),
		"empty_file":     goZip(t, "", deflated("empty.txt", "")),
		"directory_only": goZip(t, "", goEntry{header: zip.FileHeader{Name: "dir/"}}),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) { expectAccepted(t, data) })
	}
}

func TestValidateArchive_GitHubArchiveLayout(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	root := "harness-" + sha + "/"
	data := goZip(t, sha,
		goEntry{header: zip.FileHeader{Name: root}},
		deflated(root+"README.md", "# harness"),
		goEntry{header: zip.FileHeader{Name: root + "rules/"}},
		deflated(root+"rules/main.md", "rule"),
	)
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || r.Comment != sha || r.File[1].Flags&0x8 == 0 {
		t.Fatalf("fixture is not GitHub-like: err=%v", err)
	}
	expectAccepted(t, data)
}

func TestValidateArchive_DataDescriptorWithAndWithoutSignature(t *testing.T) {
	cases := map[string]int{"signed_16_bytes": 16, "unsigned_12_bytes": 12}
	for name, size := range cases {
		t.Run(name, func(t *testing.T) {
			expectAccepted(t, rawZip{entries: []rawEntry{
				{name: "a.txt", data: []byte("first"), descriptor: size},
				{name: "b.txt", data: []byte("second"), descriptor: size},
			}}.build())
		})
	}
	t.Run("mixed", func(t *testing.T) {
		expectAccepted(t, rawZip{entries: []rawEntry{
			{name: "a.txt", data: []byte("first"), descriptor: 12},
			{name: "b.txt", data: []byte("second")},
			{name: "c.txt", data: []byte("third"), descriptor: 16},
		}}.build())
	})
}

func TestValidateArchive_MaxComment(t *testing.T) {
	expectAccepted(t, rawZip{entries: twoEntries(), comment: bytes.Repeat([]byte("c"), 65535)}.build())
}

func TestValidateArchive_LocalExtraDiffersFromCentral(t *testing.T) {
	expectAccepted(t, rawZip{entries: []rawEntry{{name: "a.txt", data: []byte("a"), localExtra: []byte{0xca, 0xfe, 0, 0}}}}.build())
}

func TestValidateArchive_AllowedNames(t *testing.T) {
	for _, name := range []string{"a..b", "./a", "dir/", "a//b", "ab:c", "dir/a:b", "..a", "a/..b/c", "한글.md"} {
		t.Run(name, func(t *testing.T) {
			expectAccepted(t, rawZip{entries: []rawEntry{{name: name, data: []byte("x")}}}.build())
		})
	}
}

func TestValidateArchive_RejectedNames(t *testing.T) {
	// A one-letter name before ":" is a drive-relative path on Windows ("a:b" is "b" on drive A:).
	for _, name := range []string{`..\x`, "C:x", "c:/x", "a:b", "../", "../x", "a/../b", "/abs", `\abs`, "a/..", "nul\x00byte"} {
		t.Run(fmt.Sprintf("%q", name), func(t *testing.T) {
			expectRejected(t, rawZip{entries: []rawEntry{{name: "ok.txt", data: []byte("x")}, {name: name, data: []byte("y")}}}.build())
		})
	}
	t.Run("empty_name", func(t *testing.T) {
		expectRejected(t, rawZip{entries: []rawEntry{{name: "", data: []byte("x")}}}.build())
	})
}

func TestValidateArchive_TooSmallOrNotZip(t *testing.T) {
	valid := rawZip{entries: twoEntries()}.build()
	cases := map[string][]byte{
		"zero_bytes":   {},
		"21_bytes":     bytes.Repeat([]byte{0x50}, 21),
		"plain_text":   []byte("this is not a zip archive at all, only text"),
		"png":          append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 128)...),
		"truncated":    valid[:len(valid)-10],
		"only_locals":  valid[:40],
		"no_entries":   goZip(t, ""),
		"eocd_comment": rawZip{entries: twoEntries(), comment: []byte("x")}.build()[:len(valid)],
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) { expectRejected(t, data) })
	}
}

func TestValidateArchive_CountFieldTampered(t *testing.T) {
	cases := map[string]rawZip{
		"fewer_counted": {entries: twoEntries(), diskEntries: u16(1), totalEntries: u16(1)},
		"more_counted":  {entries: twoEntries(), diskEntries: u16(3), totalEntries: u16(3)},
	}
	for name, z := range cases {
		t.Run(name, func(t *testing.T) { expectRejected(t, z.build()) })
	}
}

func TestValidateArchive_FakeEOCDInComment(t *testing.T) {
	plain := rawZip{entries: twoEntries()}.build()
	fake := append([]byte{}, plain[len(plain)-22:]...)
	data := rawZip{entries: twoEntries(), comment: fake}.build()
	if _, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err == nil {
		t.Logf("archive/zip accepts the fake end record too; the checker must not")
	}
	expectRejected(t, data)
}

func TestValidateArchive_DirectoryOutOfBounds(t *testing.T) {
	cases := map[string]rawZip{
		"offset_past_file":    {entries: twoEntries(), dirOffset: u32(1 << 30)},
		"size_past_file":      {entries: twoEntries(), dirSize: u32(1 << 30)},
		"directory_too_short": {entries: twoEntries(), dirSize: u32(46)},
		"local_offset_past_directory": {entries: []rawEntry{
			{name: "a.txt", data: []byte("a")},
			{name: "b.txt", data: []byte("b"), offset: u32(1 << 20)},
		}},
		"compressed_size_past_directory": {entries: []rawEntry{
			{name: "a.txt", data: []byte("a"), csize: u32(1 << 20)},
		}},
	}
	for name, z := range cases {
		t.Run(name, func(t *testing.T) { expectRejected(t, z.build()) })
	}
}

func TestValidateArchive_PrependedData(t *testing.T) {
	t.Run("offsets_not_shifted", func(t *testing.T) {
		data := append([]byte("MZ self-extractor stub ................................"), rawZip{entries: twoEntries()}.build()...)
		expectRejected(t, data)
	})
	t.Run("offsets_shifted", func(t *testing.T) {
		expectRejected(t, rawZip{prefix: []byte("MZ self-extractor stub"), entries: twoEntries()}.build())
	})
}

func TestValidateArchive_LocalHeaderMismatch(t *testing.T) {
	cases := map[string][]rawEntry{
		"local_name_differs": {{name: "a.txt", data: []byte("a")}, {name: "b.txt", localName: str("evil.sh"), data: []byte("b")}},
		"local_name_longer":  {{name: "a.txt", data: []byte("a"), localName: str("a.txt.exe")}},
		"local_signature":    {{name: "a.txt", data: []byte("a")}, {name: "b.txt", data: []byte("b"), localSig: 0x12345678}},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) { expectRejected(t, rawZip{entries: entries}.build()) })
	}
}

func TestValidateArchive_CentralSignatureBroken(t *testing.T) {
	expectRejected(t, rawZip{entries: twoEntries(), centralSig: u32(0x02014b51)}.build())
}

func TestValidateArchive_HiddenEntryBetweenEntries(t *testing.T) {
	hidden := rawZip{entries: []rawEntry{{name: "hidden.sh", data: []byte("rm -rf ~")}}}.build()
	hiddenLocal := hidden[:30+len("hidden.sh")+len("rm -rf ~")]
	expectRejected(t, rawZip{entries: twoEntries(), after: map[int][]byte{0: hiddenLocal}}.build())
}

func TestValidateArchive_TrailingBytesBeforeDirectory(t *testing.T) {
	expectRejected(t, rawZip{entries: twoEntries(), after: map[int][]byte{1: []byte("junk")}}.build())
}

func TestValidateArchive_OverlappingEntries(t *testing.T) {
	expectRejected(t, rawZip{entries: []rawEntry{
		{name: "a.txt", data: []byte("a")},
		{name: "a.txt", data: []byte("a"), offset: u32(0)},
	}}.build())
}

func TestValidateArchive_BadDataDescriptor(t *testing.T) {
	cases := map[string]rawZip{
		"eight_bytes": {entries: []rawEntry{{name: "a.txt", data: []byte("first"), descriptor: 8}}},
		"16_bytes_without_signature": {
			entries: []rawEntry{{name: "a.txt", data: []byte("first"), descriptor: 12}},
			after:   map[int][]byte{0: make([]byte, 4)},
		},
	}
	for name, z := range cases {
		t.Run(name, func(t *testing.T) { expectRejected(t, z.build()) })
	}
}

func TestValidateArchive_MultiDisk(t *testing.T) {
	cases := map[string]rawZip{
		"disk_number":       {entries: twoEntries(), disk: 1},
		"directory_disk":    {entries: twoEntries(), dirDisk: 1},
		"disk_entry_count":  {entries: twoEntries(), diskEntries: u16(1)},
		"entry_disk_number": {entries: []rawEntry{{name: "a.txt", data: []byte("a"), diskStart: 1}}},
	}
	for name, z := range cases {
		t.Run(name, func(t *testing.T) { expectRejected(t, z.build()) })
	}
}

func TestValidateArchive_Zip64Markers(t *testing.T) {
	cases := map[string]rawZip{
		"total_entries":   {entries: twoEntries(), diskEntries: u16(0xFFFF), totalEntries: u16(0xFFFF)},
		"directory_size":  {entries: twoEntries(), dirSize: u32(0xFFFFFFFF)},
		"directory_start": {entries: twoEntries(), dirOffset: u32(0xFFFFFFFF)},
		"entry_size":      {entries: []rawEntry{{name: "a.txt", data: []byte("a"), csize: u32(0xFFFFFFFF)}}},
		"entry_offset":    {entries: []rawEntry{{name: "a.txt", data: []byte("a"), offset: u32(0xFFFFFFFF)}}},
		"entry_disk":      {entries: []rawEntry{{name: "a.txt", data: []byte("a"), diskStart: 0xFFFF}}},
	}
	for name, z := range cases {
		t.Run(name, func(t *testing.T) { expectRejected(t, z.build()) })
	}
}

func manyEntries(n int) []rawEntry {
	entries := make([]rawEntry, n)
	for i := range entries {
		entries[i] = rawEntry{name: fmt.Sprintf("f%05d", i)}
	}
	return entries
}

func TestValidateArchive_EntryLimit(t *testing.T) {
	t.Run("10000_entries", func(t *testing.T) {
		expectAccepted(t, rawZip{entries: manyEntries(preset.MaxArchiveEntries)}.build())
	})
	t.Run("10001_entries", func(t *testing.T) {
		expectRejected(t, rawZip{entries: manyEntries(preset.MaxArchiveEntries + 1)}.build())
	})
	t.Run("10001_headers_counted_as_10000", func(t *testing.T) {
		n := uint16(preset.MaxArchiveEntries)
		expectRejected(t, rawZip{entries: manyEntries(preset.MaxArchiveEntries + 1), diskEntries: &n, totalEntries: &n}.build())
	})
}
