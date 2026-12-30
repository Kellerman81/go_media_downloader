package photos

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// TestReadMeta: the same EXIF (written by exiftool) is read from every
// container; XMP keywords become tags, People/... a person.
func TestReadMeta(t *testing.T) {
	taken := time.Date(2021, 7, 4, 18, 30, 0, 0, time.UTC)

	items := []string{"sample.jpg", "sample.png", "sample.webp", "sample.tif", "sample.avif"}
	for itemIndex := range items {
		f := items[itemIndex]
		m, err := ReadMeta("testdata/" + f)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}

		if !m.Taken.Equal(taken) || m.TakenSource != "exif" {
			t.Errorf("%s: taken %v (%s)", f, m.Taken, m.TakenSource)
		}

		if m.Camera != "Google Pixel 7" || !m.HasGPS || math.Abs(m.Lat-48.137) > 1e-6 ||
			math.Abs(m.Lon+11.575) > 1e-6 {
			t.Errorf("%s: camera %q gps %v %f,%f", f, m.Camera, m.HasGPS, m.Lat, m.Lon)
		}

		if m.Width != 64 || m.Height != 48 || m.Orientation != 6 {
			t.Errorf("%s: %dx%d orientation %d", f, m.Width, m.Height, m.Orientation)
		}

		if f != "sample.avif" &&
			(!slices.Equal(m.Tags, []string{"Urlaub", "Strand"}) || !slices.Equal(m.Persons, []string{"Anna"})) {
			t.Errorf("%s: tags %v persons %v", f, m.Tags, m.Persons)
		}
	}
}

// TestReadMetaSidecar: a file without metadata gets date, rating,
// position, tags and persons from its .xmp sidecar (digiKam hierarchy,
// MWG face region).
func TestReadMetaSidecar(t *testing.T) {
	m, err := ReadMeta("testdata/nodate.jpg")
	if err != nil {
		t.Fatal(err)
	}

	if m.Taken.Format(time.DateTime) != "2016-09-10 20:53:50" || m.TakenSource != "xmp" ||
		m.Rating != 4 {
		t.Errorf("date %v (%s) rating %d", m.Taken, m.TakenSource, m.Rating)
	}

	if !m.HasGPS || math.Abs(m.Lat-51.508333) > 1e-5 || math.Abs(m.Lon+0.125) > 1e-6 {
		t.Errorf("gps %f,%f", m.Lat, m.Lon)
	}

	if !slices.Equal(m.Tags, []string{"London"}) ||
		!slices.Equal(m.Persons, []string{"Ben", "Clara"}) {
		t.Errorf("tags %v persons %v", m.Tags, m.Persons)
	}
}

func TestDateFromName(t *testing.T) {
	for name, want := range map[string]string{
		"2020-06-08 12.01.06 (1).jpg":           "2020-06-08 12:01:06",
		"IMG_20200608_120106.jpg":               "2020-06-08 12:01:06",
		"PXL_20231224_180000123.jpg":            "2023-12-24 18:00:00",
		"Screenshot_2019-01-31-23-59-58.png":    "2019-01-31 23:59:58",
		"Island_2019-05-09.JPG":                 "2019-05-09 00:00:00",
		"14212101_10210266466367896_4508_n.jpg": "",
		"2019-02-30 birthday.jpg":               "",
	} {
		got, ok := DateFromName(name)
		if want == "" {
			if ok {
				t.Errorf("%s: %v", name, got)
			}

			continue
		}

		if !ok || got.Format(time.DateTime) != want {
			t.Errorf("%s: %v %v, want %s", name, got, ok, want)
		}
	}
}

func TestCameraName(t *testing.T) {
	cList := [][3]string{
		{"Canon", "Canon EOS 80D", "Canon EOS 80D"},
		{"Apple", "iPhone 15", "Apple iPhone 15"},
		{"NIKON CORPORATION", "NIKON D750", "NIKON D750"},
		{"", "X100V", "X100V"},
		{"Sony", "", "Sony"},
	}
	for cIndex := range cList {
		c := &cList[cIndex]

		if got := cameraName(c[0], c[1]); got != c[2] {
			t.Errorf("%q %q: %q", c[0], c[1], got)
		}
	}
}

// damagedJPEG is a JPEG whose picture can't be decoded (a frame header
// that doesn't fit its length) with preview as its EXIF thumbnail.
func damagedJPEG(t *testing.T, preview []byte) []byte {
	t.Helper()

	// TIFF: header, IFD0 without entries, IFD1 with the preview's offset
	// and length, then the preview.
	tiff := []byte("II*\x00\x08\x00\x00\x00" + "\x00\x00" + "\x0e\x00\x00\x00")
	ifd1 := make([]byte, 2+2*12+4)
	binary.LittleEndian.PutUint16(ifd1, 2)

	tagList := []uint16{tagThumbOffset, tagThumbLength}
	for elementIndex := range tagList {
		e := ifd1[2+elementIndex*12:]
		binary.LittleEndian.PutUint16(e, tagList[elementIndex])
		binary.LittleEndian.PutUint16(e[2:], 4)
		binary.LittleEndian.PutUint32(e[4:], 1)
	}

	binary.LittleEndian.PutUint32(ifd1[2+8:], uint32(len(tiff)+len(ifd1)))
	binary.LittleEndian.PutUint32(ifd1[2+12+8:], uint32(len(preview)))
	tiff = append(append(tiff, ifd1...), preview...)

	app1 := append([]byte("Exif\x00\x00"), tiff...)

	var b bytes.Buffer

	b.Write([]byte{0xFF, 0xD8, 0xFF, 0xE1})
	_ = binary.Write(&b, binary.BigEndian, uint16(len(app1)+2))
	b.Write(app1)
	// SOF0: 640x480 with 3 components, but a length for none of them.
	b.Write([]byte{0xFF, 0xC0, 0x00, 0x08, 0x08, 0x01, 0xE0, 0x02, 0x80, 0x03})
	b.Write(bytes.Repeat([]byte{0x5A}, 512))
	b.Write([]byte{0xFF, 0xD9})

	return b.Bytes()
}

func TestExifThumbnail(t *testing.T) {
	var preview bytes.Buffer
	if err := jpeg.Encode(&preview, image.NewRGBA(image.Rect(0, 0, 16, 12)), nil); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()

	pic := filepath.Join(dir, "DSCF0391.JPG")
	if err := os.WriteFile(pic, damagedJPEG(t, preview.Bytes()), 0o644); err != nil {
		t.Fatal(err)
	}

	if got := ExifThumbnail(pic); !bytes.Equal(got, preview.Bytes()) {
		t.Fatalf("preview: %d bytes, want %d", len(got), preview.Len())
	}

	if got := ExifThumbnail(filepath.Join("testdata", "sample.png")); got != nil {
		t.Fatalf("PNG has a preview of %d bytes", len(got))
	}
}

// TestReadTIFFXMPAfterTags: an XMP block inside the EXIF is read after the
// other tags, so its date wins over the EXIF DateTime (file changed).
func TestReadTIFFXMPAfterTags(t *testing.T) {
	dateTime := []byte("2020:01:02 03:04:05\x00")
	xmp := []byte(`<x:xmpmeta exif:DateTimeOriginal="2019:05:06 07:08:09"/>`)

	// Header, IFD at 8 with two entries, data after the IFD.
	b := []byte("II*\x00\x08\x00\x00\x00")
	b = binary.LittleEndian.AppendUint16(b, 2)
	dataOff := uint32(8 + 2 + 2*12 + 4)

	entry := func(tag, typ uint16, value []byte, off uint32) {
		b = binary.LittleEndian.AppendUint16(b, tag)
		b = binary.LittleEndian.AppendUint16(b, typ)
		b = binary.LittleEndian.AppendUint32(b, uint32(len(value)))
		b = binary.LittleEndian.AppendUint32(b, off)
	}

	entry(tagXMP, 7, xmp, dataOff)
	entry(tagDateTime, 2, dateTime, dataOff+uint32(len(xmp)))
	b = binary.LittleEndian.AppendUint32(b, 0)
	b = append(b, xmp...)
	b = append(b, dateTime...)

	var m Meta

	readTIFF(b, &m)

	if want := time.Date(
		2019,
		5,
		6,
		7,
		8,
		9,
		0,
		time.UTC,
	); !m.Taken.Equal(want) ||
		m.TakenSource != "xmp" {
		t.Errorf("taken %v (%s), want %v (xmp)", m.Taken, m.TakenSource, want)
	}
}
