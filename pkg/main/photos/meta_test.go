package photos

import (
	"math"
	"slices"
	"testing"
	"time"
)

// TestReadMeta: the same EXIF (written by exiftool) is read from every
// container; XMP keywords become tags, People/... a person.
func TestReadMeta(t *testing.T) {
	taken := time.Date(2021, 7, 4, 18, 30, 0, 0, time.UTC)

	for _, f := range []string{"sample.jpg", "sample.png", "sample.webp", "sample.tif", "sample.avif"} {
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
	for _, c := range [][3]string{
		{"Canon", "Canon EOS 80D", "Canon EOS 80D"},
		{"Apple", "iPhone 15", "Apple iPhone 15"},
		{"NIKON CORPORATION", "NIKON D750", "NIKON D750"},
		{"", "X100V", "X100V"},
		{"Sony", "", "Sony"},
	} {
		if got := cameraName(c[0], c[1]); got != c[2] {
			t.Errorf("%q %q: %q", c[0], c[1], got)
		}
	}
}
