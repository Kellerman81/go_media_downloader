// Package photos is the pictures category: it scans the folders of the
// [[media.pictures]] groups into the pictures table, reads what the files
// say about themselves (EXIF, XMP), names the places of GPS positions and,
// with an AI service, tags content and faces.
package photos

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	_ "image/gif"  // dimensions of GIFs
	_ "image/jpeg" // dimensions of JPEGs without SOF in the first segments
	_ "image/png"  // dimensions of PNGs
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Meta is what a picture file says about itself.
type Meta struct {
	Width, Height int
	// Orientation is EXIF's 1-8 (1: as stored; 5-8: turned by 90°).
	Orientation int
	// Taken is when the picture was taken, local time of the camera (stored
	// without a zone); TakenSource where it came from: exif, xmp, name, file.
	Taken       time.Time
	TakenSource string
	Camera      string
	Lens        string
	Lat, Lon    float64
	HasGPS      bool
	Rating      int
	Tags        []string
	Persons     []string
}

// Extensions are the picture files the scanner takes, with whether browsers
// show them as they are (the others are shown converted).
var Extensions = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".jpe":  true,
	".jfif": true,
	".png":  true,
	".gif":  true,
	".webp": true,
	".avif": true,
	".heic": false,
	".heif": false,
	".tif":  false,
	".tiff": false,
	".bmp":  false,
	".cur":  false,
	".dds":  false,
	".exr":  false,
	".fts":  false,
	".hdr":  false,
	".ico":  false,
	".jp2":  false,
	".jps":  false,
	".mng":  false,
	".pam":  false,
	".pbm":  false,
	".pcd":  false,
	".pcx":  false,
	".pfm":  false,
	".pgm":  false,
	".pnm":  false,
	".ppm":  false,
	".psd":  false,
	".ras":  false,
	".sgi":  false,
	".tga":  false,
	".wbmp": false,
	".xbm":  false,
	".xpm":  false,
	".xwd":  false,
}

// headSize is how much of a file is read to find its metadata, maxHead
// how much when the picture size lies further in (a large ICC profile
// before a JPEG's frame) or a TIFF's tags point further.
const (
	headSize = 128 << 10
	maxHead  = 2 << 20
)

// ReadMeta reads a picture's metadata; what can't be read stays empty.
// The XMP sidecar (file.ext.xmp or file.xmp) adds tags, persons, rating and
// a date the file lacks; the file name and modification time are the last
// resort for the date.
func ReadMeta(path string) (Meta, error) {
	m, st, _, _, err := rawMeta(path)
	if err != nil {
		return m, err
	}

	sides := []string{
		logger.JoinStrings(path, ".xmp"),
		logger.JoinStrings(strings.TrimSuffix(path, filepath.Ext(path)), ".xmp"),
	}
	for sideIndex := range sides {
		side := sides[sideIndex]
		if b, err := os.ReadFile(side); err == nil {
			readXMP(b, &m, "xmp")

			break
		}
	}

	if m.Taken.IsZero() {
		if t, ok := DateFromName(filepath.Base(path)); ok {
			m.Taken, m.TakenSource = t, "name"
		}
	}

	if m.Taken.IsZero() {
		mt := st.ModTime()

		m.Taken, m.TakenSource = time.Date(
			mt.Year(),
			mt.Month(),
			mt.Day(),
			mt.Hour(),
			mt.Minute(),
			mt.Second(),
			0,
			time.UTC,
		), "file"
	}

	if m.Orientation == 0 {
		m.Orientation = 1
	}

	return m, nil
}

// rawMeta reads what the file itself holds (no sidecar, no fallbacks)
// and its EXIF (TIFF) and XMP blocks.
func rawMeta(path string) (m Meta, st os.FileInfo, tiff, xmp []byte, err error) {
	f, err := os.Open(path)
	if err != nil {
		return m, nil, nil, nil, err
	}
	defer f.Close()

	st, err = f.Stat()
	if err != nil {
		return m, nil, nil, nil, err
	}

	head := make([]byte, min(st.Size(), headSize))
	if _, err := io.ReadFull(f, head); err != nil {
		return m, st, nil, nil, err
	}

	tiff, xmp = containerMeta(f, st.Size(), head, &m)
	if m.Width == 0 && st.Size() > int64(len(head)) && !isHEIF(head) {
		head = make([]byte, min(st.Size(), maxHead))
		if _, err := f.ReadAt(head, 0); err != nil && !errors.Is(err, io.EOF) {
			return m, st, nil, nil, err
		}

		m = Meta{}
		tiff, xmp = containerMeta(f, st.Size(), head, &m)
	}

	if m.Width == 0 {
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(head)); err == nil {
			m.Width, m.Height = cfg.Width, cfg.Height
		}
	}

	if tiff != nil {
		readTIFF(tiff, &m)
	}

	if xmp != nil {
		readXMP(xmp, &m, "xmp")
	}

	return m, st, tiff, xmp, nil
}

func isHEIF(head []byte) bool { return len(head) > 12 && string(head[4:8]) == "ftyp" }

// containerMeta finds the EXIF (TIFF) and XMP blocks and the size in the
// file's container.
func containerMeta(f io.ReaderAt, size int64, head []byte, m *Meta) (tiff, xmp []byte) {
	switch {
	case len(head) > 3 && head[0] == 0xFF && head[1] == 0xD8:
		tiff, xmp = jpegSegments(head, m)
	case bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n")):
		tiff, xmp = pngChunks(head, m)
	case len(head) > 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		tiff, xmp = webpChunks(head, m)
	case len(head) > 12 && string(head[4:8]) == "ftyp":
		tiff = heifExif(f, size, m)
	case len(head) > 8 && (string(head[:4]) == "II*\x00" || string(head[:4]) == "MM\x00*"):
		tiff = head
	case len(head) > 26 && string(head[:2]) == "BM":
		m.Width = int(
			int32(binary.LittleEndian.Uint32(head[18:])),
		)
		m.Height = abs(
			int(int32(binary.LittleEndian.Uint32(head[22:]))),
		)
	}

	return tiff, xmp
}

func abs(n int) int {
	if n < 0 {
		return -n
	}

	return n
}

// jpegSegments walks a JPEG's markers up to the image data: the EXIF and
// XMP segments and the frame size.
func jpegSegments(b []byte, m *Meta) (tiff, xmp []byte) {
	i := 2
	for i+4 <= len(b) {
		if b[i] != 0xFF {
			return tiff, xmp
		}

		marker := b[i+1]
		if marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) ||
			marker == 0xFF {
			i++
			continue
		}

		n := int(binary.BigEndian.Uint16(b[i+2:]))
		if n < 2 || i+2+n > len(b) {
			return tiff, xmp
		}

		seg := b[i+4 : i+2+n]

		switch {
		case marker == 0xE1 && bytes.HasPrefix(seg, []byte("Exif\x00\x00")) && tiff == nil:
			tiff = seg[6:]
		case marker == 0xE1 && bytes.HasPrefix(seg, []byte("http://ns.adobe.com/xap/1.0/\x00")):
			xmp = seg[29:]
		case marker >= 0xC0 && marker <= 0xCF && marker != 0xC4 && marker != 0xC8 && marker != 0xCC && len(seg) >= 5:
			m.Height, m.Width = int(
				binary.BigEndian.Uint16(seg[1:]),
			), int(
				binary.BigEndian.Uint16(seg[3:]),
			)

			return tiff, xmp

		case marker == 0xDA:
			return tiff, xmp
		}

		i += 2 + n
	}

	return tiff, xmp
}

// pngChunks reads a PNG's size, eXIf chunk and XMP text.
func pngChunks(b []byte, m *Meta) (tiff, xmp []byte) {
	i := 8
	for i+12 <= len(b) {
		n := int(binary.BigEndian.Uint32(b[i:]))
		typ := string(b[i+4 : i+8])

		if n < 0 || i+12+n > len(b) {
			break
		}

		data := b[i+8 : i+8+n]

		switch typ {
		case "IHDR":
			if n >= 8 {
				m.Width, m.Height = int(
					binary.BigEndian.Uint32(data),
				), int(
					binary.BigEndian.Uint32(data[4:]),
				)
			}

		case "eXIf":
			tiff = data
		case "iTXt":
			if bytes.HasPrefix(data, []byte("XML:com.adobe.xmp\x00")) {
				xmp = data
			}

		case "IDAT", "IEND":
			return tiff, xmp
		}

		i += 12 + n
	}

	return tiff, xmp
}

// webpChunks reads a WebP's size and EXIF and XMP chunks.
func webpChunks(b []byte, m *Meta) (tiff, xmp []byte) {
	i := 12
	for i+8 <= len(b) {
		typ := string(b[i : i+4])
		n := int(binary.LittleEndian.Uint32(b[i+4:]))

		if n < 0 || i+8+n > len(b) {
			break
		}

		data := b[i+8 : i+8+n]

		switch typ {
		case "VP8X":
			if n >= 10 {
				m.Width = int(uint32(data[4])|uint32(data[5])<<8|uint32(data[6])<<16) + 1
				m.Height = int(uint32(data[7])|uint32(data[8])<<8|uint32(data[9])<<16) + 1
			}

		case "VP8 ":
			if n >= 10 && m.Width == 0 {
				m.Width, m.Height = int(
					binary.LittleEndian.Uint16(data[6:])&0x3FFF,
				), int(
					binary.LittleEndian.Uint16(data[8:])&0x3FFF,
				)
			}

		case "VP8L":
			if n >= 5 && m.Width == 0 {
				v := binary.LittleEndian.Uint32(data[1:])

				m.Width, m.Height = int(v&0x3FFF)+1, int((v>>14)&0x3FFF)+1
			}

		case "EXIF":
			tiff = bytes.TrimPrefix(data, []byte("Exif\x00\x00"))
		case "XMP ":
			xmp = data
		}

		i += 8 + n + n%2
	}

	return tiff, xmp
}

// errBox: a broken ISOBMFF box.
var errBox = errors.New("broken box")

// heifExif finds the EXIF item and the picture size of a HEIF/AVIF file
// (ISOBMFF: meta box with iinf, iloc and the ispe properties).
func heifExif(f io.ReaderAt, size int64, m *Meta) []byte {
	var meta []byte

	for off := int64(0); off < size; {
		hdr := make([]byte, 16)
		if _, err := f.ReadAt(hdr[:8], off); err != nil {
			return nil
		}

		n, typ, hl := int64(binary.BigEndian.Uint32(hdr)), string(hdr[4:8]), int64(8)
		if n == 1 {
			if _, err := f.ReadAt(hdr[8:16], off+8); err != nil {
				return nil
			}

			n, hl = int64(binary.BigEndian.Uint64(hdr[8:])), 16 // box sizes fit
		}

		if n == 0 {
			n = size - off
		}

		if n < hl {
			return nil
		}

		if typ == "meta" {
			if n > 8<<20 {
				return nil
			}

			meta = make([]byte, n-hl)
			if _, err := f.ReadAt(meta, off+hl); err != nil {
				return nil
			}

			break
		}

		off += n
	}

	if len(meta) < 4 {
		return nil
	}

	var (
		exifItem uint32
		locs     = make(map[uint32][2]uint64)
		maxW     int
	)

	// meta is a full box: version and flags, then child boxes.
	_ = walkBoxes(meta[4:], func(typ string, body []byte) error {
		switch typ {
		case "iinf":
			exifItem = heifExifItem(body)
		case "iloc":
			heifLocations(body, locs)
		case "iprp":
			_ = walkBoxes(body, func(typ string, body []byte) error {
				if typ == "ipco" {
					_ = walkBoxes(body, func(typ string, body []byte) error {
						if typ == "ispe" && len(body) >= 12 {
							// The largest size is the picture (others are thumbnails or tiles).
							if w := int(binary.BigEndian.Uint32(body[4:])); w > maxW {
								maxW, m.Width, m.Height = w, w, int(
									binary.BigEndian.Uint32(body[8:]),
								)
							}
						}

						return nil
					})
				}

				return nil
			})
		}

		return nil
	})

	loc, ok := locs[exifItem]
	if exifItem == 0 || !ok || loc[1] < 8 || loc[1] > 4<<20 {
		return nil
	}

	data := make([]byte, loc[1])
	if _, err := f.ReadAt(data, int64(loc[0])); err != nil { // checked offsets
		return nil
	}

	// The item starts with the offset of the TIFF header after these 4 bytes.
	skip := int(binary.BigEndian.Uint32(data))
	if 4+skip >= len(data) {
		return nil
	}

	return data[4+skip:]
}

func walkBoxes(b []byte, fn func(typ string, body []byte) error) error {
	for len(b) >= 8 {
		n := int(binary.BigEndian.Uint32(b))
		if n < 8 || n > len(b) {
			return errBox
		}

		if err := fn(string(b[4:8]), b[8:n]); err != nil {
			return err
		}

		b = b[n:]
	}

	return nil
}

// heifExifItem is the ID of the item of type Exif in an iinf box.
func heifExifItem(b []byte) uint32 {
	if len(b) < 6 {
		return 0
	}

	skip := 6 // version, flags, 16-bit count
	if b[0] > 0 {
		skip = 8 // 32-bit count
	}

	var id uint32

	_ = walkBoxes(b[skip:], func(typ string, body []byte) error {
		if typ != "infe" || len(body) < 4 || body[0] < 2 {
			return nil
		}

		p := 4

		var item uint32

		if body[0] == 2 {
			if len(body) < p+8 {
				return nil
			}

			item, p = uint32(binary.BigEndian.Uint16(body[p:])), p+2
		} else {
			if len(body) < p+10 {
				return nil
			}

			item, p = binary.BigEndian.Uint32(body[p:]), p+4
		}

		p += 2 // protection index

		if string(body[p:p+4]) == "Exif" {
			id = item
		}

		return nil
	})

	return id
}

// heifLocations reads an iloc box: item ID -> file offset and length of its
// first extent (construction method 0, file offsets).
func heifLocations(b []byte, out map[uint32][2]uint64) {
	if len(b) < 8 {
		return
	}

	version := b[0]
	offSize, lenSize := int(b[4]>>4), int(b[4]&0xF)
	baseSize, idxSize := int(b[5]>>4), 0

	if version == 1 || version == 2 {
		idxSize = int(b[5] & 0xF)
	}

	p := 6

	var count int

	read := func(n int) (uint64, bool) {
		if p+n > len(b) {
			return 0, false
		}

		var v uint64

		for iteration := range n {
			v = v<<8 | uint64(b[p+iteration])
		}

		p += n

		return v, true
	}

	if version < 2 {
		v, ok := read(2)
		if !ok {
			return
		}

		count = int(v) // 16 bit
	} else {
		v, ok := read(4)
		if !ok {
			return
		}

		count = int(v) // 32 bit
	}

	for range count {
		idBytes := 2
		if version == 2 {
			idBytes = 4
		}

		id, ok := read(idBytes)
		if !ok {
			return
		}

		method := uint64(0)
		if version == 1 || version == 2 {
			v, ok := read(2)
			if !ok {
				return
			}

			method = v & 0xF
		}

		if _, ok := read(2); !ok { // data reference index
			return
		}

		base, ok := read(baseSize)
		if !ok {
			return
		}

		ext, ok := read(2)
		if !ok {
			return
		}

		for e := range int(ext) { // 16 bit
			if _, ok := read(idxSize); !ok {
				return
			}

			off, ok1 := read(offSize)
			n, ok2 := read(lenSize)

			if !ok1 || !ok2 {
				return
			}

			if e == 0 && method == 0 {
				out[uint32(id)] = [2]uint64{base + off, n} // item IDs fit
			}
		}
	}
}

// TIFF tags read from the IFDs.
const (
	tagMake          = 0x010F
	tagModel         = 0x0110
	tagOrientation   = 0x0112
	tagDateTime      = 0x0132
	tagExifIFD       = 0x8769
	tagGPSIFD        = 0x8825
	tagDateOriginal  = 0x9003
	tagDateDigitized = 0x9004
	tagPixelX        = 0xA002
	tagPixelY        = 0xA003
	tagLensModel     = 0xA434
	tagImageWidth    = 0x0100
	tagImageLength   = 0x0101
	tagXMP           = 0x02BC
)

type tiffReader struct {
	b  []byte
	bo binary.ByteOrder
}

type ifdEntry struct {
	tag, typ uint16
	count    uint32
	value    []byte // the value bytes (inline or at the offset)
}

var typeSizes = map[uint16]int{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 7: 1, 9: 4, 10: 8}

func (r *tiffReader) ifd(off uint32) []ifdEntry {
	if int(off)+2 > len(r.b) {
		return nil
	}

	n := int(r.bo.Uint16(r.b[off:]))
	if int(off)+2+n*12 > len(r.b) {
		return nil
	}

	out := make([]ifdEntry, 0, n)

	for iteration := range n {
		e := r.b[int(off)+2+iteration*12:]
		ent := ifdEntry{tag: r.bo.Uint16(e), typ: r.bo.Uint16(e[2:]), count: r.bo.Uint32(e[4:])}

		size := typeSizes[ent.typ] * int(ent.count)
		if size <= 0 || size > 1<<20 {
			continue
		}

		if size <= 4 {
			ent.value = e[8 : 8+size]
		} else {
			p := int(r.bo.Uint32(e[8:]))
			if p < 0 || p+size > len(r.b) {
				continue
			}

			ent.value = r.b[p : p+size]
		}

		out = append(out, ent)
	}

	return out
}

func (r *tiffReader) str(e ifdEntry) string {
	return strings.TrimSpace(strings.TrimRight(string(e.value), "\x00"))
}

func (r *tiffReader) uint(e ifdEntry) uint32 {
	switch e.typ {
	case 3:
		return uint32(r.bo.Uint16(e.value))
	case 4, 9:
		return r.bo.Uint32(e.value)
	case 1, 7:
		return uint32(e.value[0])
	}

	return 0
}

func (r *tiffReader) rationals(e ifdEntry) []float64 {
	if e.typ != 5 && e.typ != 10 {
		return nil
	}

	out := make([]float64, 0, e.count)

	for iteration := 0; iteration+8 <= len(e.value); iteration += 8 {
		num, den := r.bo.Uint32(e.value[iteration:]), r.bo.Uint32(e.value[iteration+4:])
		if den == 0 {
			out = append(out, 0)
			continue
		}

		if e.typ == 10 {
			out = append(
				out,
				float64(int32(num))/float64(int32(den)),
			)
		} else {
			out = append(out, float64(num)/float64(den))
		}
	}

	return out
}

// readTIFF reads the EXIF fields of a TIFF block into m.
func readTIFF(b []byte, m *Meta) {
	if len(b) < 8 {
		return
	}

	r := &tiffReader{b: b}

	switch string(b[:2]) {
	case "II":
		r.bo = binary.LittleEndian
	case "MM":
		r.bo = binary.BigEndian
	default:
		return
	}

	var exifOff, gpsOff uint32

	var dateTime, dateOrig, dateDigit string

	make_, model := "", ""

	var xmpBlock []byte

	items := r.ifd(r.bo.Uint32(b[4:]))
	for itemIndex := range items {
		e := items[itemIndex]
		switch e.tag {
		case tagMake:
			make_ = r.str(e)
		case tagModel:
			model = r.str(e)
		case tagOrientation:
			if o := int(r.uint(e)); o >= 1 && o <= 8 {
				m.Orientation = o
			}

		case tagDateTime:
			dateTime = r.str(e)
		case tagExifIFD:
			exifOff = r.uint(e)
		case tagGPSIFD:
			gpsOff = r.uint(e)
		case tagXMP:
			// Read after the tags, so XMP wins. The first block wins, as
			// with the deferred calls this replaces.
			if xmpBlock == nil {
				xmpBlock = e.value
			}

		case tagImageWidth:
			if m.Width == 0 {
				m.Width = int(r.uint(e))
			}

		case tagImageLength:
			if m.Height == 0 {
				m.Height = int(r.uint(e))
			}
		}
	}

	if exifOff > 0 {
		values := r.ifd(exifOff)
		for valueIndex := range values {
			e := values[valueIndex]
			switch e.tag {
			case tagDateOriginal:
				dateOrig = r.str(e)
			case tagDateDigitized:
				dateDigit = r.str(e)
			case tagLensModel:
				m.Lens = r.str(e)
			case tagPixelX:
				if m.Width == 0 {
					m.Width = int(r.uint(e))
				}

			case tagPixelY:
				if m.Height == 0 {
					m.Height = int(r.uint(e))
				}
			}
		}
	}

	if gpsOff > 0 {
		var latRef, lonRef string

		var lat, lon []float64

		entries := r.ifd(gpsOff)
		for entryIndex := range entries {
			e := entries[entryIndex]
			switch e.tag {
			case 1:
				latRef = r.str(e)
			case 2:
				lat = r.rationals(e)
			case 3:
				lonRef = r.str(e)
			case 4:
				lon = r.rationals(e)
			}
		}

		if len(lat) == 3 && len(lon) == 3 {
			la, lo := lat[0]+lat[1]/60+lat[2]/3600, lon[0]+lon[1]/60+lon[2]/3600
			if strings.EqualFold(latRef, "S") {
				la = -la
			}

			if strings.EqualFold(lonRef, "W") {
				lo = -lo
			}

			// 0,0 is what broken cameras write without a fix.
			if (la != 0 || lo != 0) && la >= -90 && la <= 90 && lo >= -180 && lo <= 180 {
				m.Lat, m.Lon, m.HasGPS = la, lo, true
			}
		}
	}

	m.Camera = cameraName(make_, model)

	dList := []string{dateOrig, dateDigit, dateTime}
	for elementIndex := range dList {
		if t, ok := parseExifTime(dList[elementIndex]); ok {
			// DateTime is when the file was last changed: an XMP date wins.
			m.Taken, m.TakenSource = t, map[bool]string{true: "exif", false: "exifmod"}[elementIndex < 2]
			break
		}
	}

	if xmpBlock != nil {
		readXMP(xmpBlock, m, "xmp")
	}
}

// cameraName joins make and model without repeating the make ("Canon Canon
// EOS 80D" -> "Canon EOS 80D").
func cameraName(mk, model string) string {
	mk, model = strings.TrimSpace(mk), strings.TrimSpace(model)

	switch {
	case model == "":
		return mk
	case mk == "" || strings.HasPrefix(strings.ToLower(model), strings.ToLower(strings.Fields(mk)[0])):
		return model
	}

	return logger.JoinStrings(mk, " ", model)
}

// parseExifTime reads "2006:01:02 15:04:05" (also with - or T, XMP's ISO
// form with a zone, which is dropped: the camera's local time is kept).
func parseExifTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(strings.TrimRight(s, "\x00"))
	if len(s) < 10 || strings.HasPrefix(s, "0000") {
		return time.Time{}, false
	}

	s = strings.Replace(s, "T", " ", 1)
	if len(s) >= 10 {
		s = logger.JoinStrings(strings.ReplaceAll(s[:10], ":", "-"), s[10:])
	}

	// Drop fractions and zones: 2020-01-02 10:11:12.345+01:00.
	if len(s) > 19 {
		s = s[:19]
	}

	layouts := []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02"}
	for layoutIndex := range layouts {
		layout := layouts[layoutIndex]
		if t, err := time.ParseInLocation(
			layout,
			s[:min(len(s), len(layout))],
			time.UTC,
		); err == nil &&
			t.Year() > 1900 {
			return t, true
		}
	}

	return time.Time{}, false
}

var nameDateRe = regexp.MustCompile(
	`(?:^|[^0-9])((?:19|20)\d\d)[-_.]?(\d\d)[-_.]?(\d\d)(?:[ _T-]?(\d\d)[.:_-]?(\d\d)[.:_-]?(\d\d)(?:\d{3})?)?(?:[^0-9]|$)`,
)

// DateFromName reads a date from a file name like "2020-06-08 12.01.06.jpg",
// "IMG_20200608_120106.jpg" or "Screenshot_2020-06-08-12-01-06.png".
func DateFromName(name string) (time.Time, bool) {
	m := nameDateRe.FindStringSubmatch(name)
	if m == nil {
		return time.Time{}, false
	}

	n := func(s string) int { v, _ := strconv.Atoi(s); return v }

	y, mo, d := n(m[1]), n(m[2]), n(m[3])
	if mo < 1 || mo > 12 || d < 1 || d > 31 {
		return time.Time{}, false
	}

	h, mi, s := 0, 0, 0
	if m[4] != "" {
		h, mi, s = n(m[4]), n(m[5]), n(m[6])
		if h > 23 || mi > 59 || s > 59 {
			h, mi, s = 0, 0, 0
		}
	}

	t := time.Date(y, time.Month(mo), d, h, mi, s, 0, time.UTC)
	if t.Day() != d || t.After(time.Now().AddDate(0, 0, 2)) {
		return time.Time{}, false
	}

	return t, true
}

// iccHeader starts the APP2 segments of a JPEG that hold its color profile;
// the number of the part and the count of parts follow.
const iccHeader = "ICC_PROFILE\x00"

// jpegICC returns the RGB color profile of a JPEG, or nil.
func jpegICC(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	b := make([]byte, maxHead)

	n, err := io.ReadFull(f, b)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil
	}

	b = b[:n]

	var icc []byte

	for i := 2; i+4 <= len(b) && b[i] == 0xFF && b[i+1] != 0xDA; {
		end := i + 2 + int(binary.BigEndian.Uint16(b[i+2:]))
		if end < i+4 || end > len(b) {
			break
		}

		seg := b[i+4 : end]
		if b[i+1] == 0xE2 && bytes.HasPrefix(seg, []byte(iccHeader)) && len(seg) > len(iccHeader)+2 {
			icc = append(icc, seg[len(iccHeader)+2:]...)
		}

		i = end
	}

	// Its header: the size first, the color space at 16.
	if len(icc) < 128 || int(binary.BigEndian.Uint32(icc)) != len(icc) || string(icc[16:20]) != "RGB " {
		return nil
	}

	return icc
}

// webpWithICC adds a color profile to a plain lossy WebP (no extended
// header yet); nil for another file.
func webpWithICC(img, icc []byte) []byte {
	if len(img) < 30 || string(img[:4]) != "RIFF" || string(img[8:16]) != "WEBPVP8 " {
		return nil
	}

	width := uint32(binary.LittleEndian.Uint16(img[26:])&0x3FFF) - 1
	height := uint32(binary.LittleEndian.Uint16(img[28:])&0x3FFF) - 1

	out := make([]byte, 0, len(img)+len(icc)+32)
	out = append(out, "RIFF\x00\x00\x00\x00WEBPVP8X"...)
	out = binary.LittleEndian.AppendUint32(out, 10)
	out = append(out, 0x20, 0, 0, 0, // the flag: has a color profile
		byte(width), byte(width>>8), byte(width>>16),
		byte(height), byte(height>>8), byte(height>>16))
	out = append(out, "ICCP"...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(icc)))
	out = append(out, icc...)

	if len(icc)%2 == 1 {
		out = append(out, 0)
	}

	out = append(out, img[12:]...)
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))

	return out
}

// EXIF tags of the embedded preview (IFD1).
const (
	tagThumbOffset = 0x0201
	tagThumbLength = 0x0202
)

// ExifThumbnail returns the small JPEG preview cameras store in the EXIF
// block of a JPEG (IFD1), or nil. It is in the orientation of the picture.
func ExifThumbnail(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	head := make([]byte, maxHead)

	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil
	}

	head = head[:n]
	if len(head) < 4 || head[0] != 0xFF || head[1] != 0xD8 {
		return nil
	}

	var m Meta

	tiff, _ := jpegSegments(head, &m)
	if len(tiff) < 8 {
		return nil
	}

	r := &tiffReader{b: tiff}

	switch string(tiff[:2]) {
	case "II":
		r.bo = binary.LittleEndian
	case "MM":
		r.bo = binary.BigEndian
	default:
		return nil
	}

	ifd0 := r.bo.Uint32(tiff[4:])
	if int(ifd0)+2 > len(tiff) {
		return nil
	}

	next := int(ifd0) + 2 + int(r.bo.Uint16(tiff[ifd0:]))*12
	if next+4 > len(tiff) {
		return nil
	}

	var off, size uint32

	items := r.ifd(r.bo.Uint32(tiff[next:]))
	for itemIndex := range items {
		e := items[itemIndex]
		switch e.tag {
		case tagThumbOffset:
			off = r.uint(e)
		case tagThumbLength:
			size = r.uint(e)
		}
	}

	end := uint64(off) + uint64(size)
	if off == 0 || size < 4 || end > uint64(len(tiff)) ||
		tiff[off] != 0xFF || tiff[off+1] != 0xD8 {
		return nil
	}

	return tiff[off:end]
}
