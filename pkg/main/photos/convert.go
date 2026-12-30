package photos

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/convert"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Conversion of new files in a picture group's upload folder (convert_image,
// convert_video of its data_import), before the scan reads them.

// convertSettle is how long an upload must be unchanged before it is
// converted.
const convertSettle = 30 * time.Second

// rescanPending: a scan for deferred uploads is planned.
var rescanPending atomic.Bool

// convertible reports whether the rules have a template for the file's kind.
func convertible(path string, r convert.Rules) bool {
	switch convert.KindOf(path) {
	case convert.KindImage:
		return r.Image != nil
	case convert.KindVideo:
		return r.Video != nil
	}

	return false
}

// convertUpload converts a new file of an upload folder when the rules ask
// for it; the file to read then (the same when nothing was converted or
// the conversion failed).
func convertUpload(ctx context.Context, path string, r convert.Rules) string {
	if !r.Any() || convert.FailedBefore(path) {
		return path
	}

	var (
		t   *convert.Template
		err error
	)

	switch convert.KindOf(path) {
	case convert.KindImage:
		if r.Image == nil {
			return path
		}

		m, _, _, _, merr := rawMeta(path)
		if merr != nil {
			return path
		}

		t = r.Needed(
			path,
			convert.Info{
				Codec:  strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), "."),
				Width:  m.Width,
				Height: m.Height,
			},
		)

	case convert.KindVideo:
		if r.Video == nil {
			return path
		}

		info, perr := convert.Probe(ctx, path)
		if perr != nil {
			return path
		}

		t = r.Needed(path, info)
	}

	if t == nil {
		return path
	}

	cctx, done, err := convert.Turn(ctx, path, t, convert.SourcePhotos)
	if err != nil {
		return path
	}
	defer done()

	var out string

	if t.Kind == convert.KindImage {
		out, err = ConvertImage(cctx, path, t, r.Originals)
	} else {
		out, err = convert.File(cctx, path, t, convert.Options{MP4: true, Originals: r.Originals})
	}

	if err != nil {
		// Cancelled on the Conversions page: the file stays as it is.
		if ctx.Err() == nil && !errors.Is(err, convert.ErrCanceled) {
			convert.MarkFailed(path)
			logger.Logtype("error", 0).
				Err(err).
				Str(logger.StrFile, path).
				Str("template", t.Name).
				Msg("Photos: conversion failed")
		}

		return path
	}

	return out
}

// ConvertImage converts a picture with the template: turned upright,
// scaled down to the template's longest side; a JPEG keeps the original's
// EXIF (its orientation set to upright) and XMP blocks.
func ConvertImage(
	ctx context.Context,
	path string,
	t *convert.Template,
	originals string,
) (string, error) {
	m, _, tiff, xmp, err := rawMeta(path)
	if err != nil {
		return "", err
	}

	if m.Orientation == 0 {
		m.Orientation = 1
	}

	chain := "null"
	if t.MaxSide > 0 && max(m.Width, m.Height) > t.MaxSide {
		chain = fmt.Sprintf(
			"scale=%d:%d:force_original_aspect_ratio=decrease:flags=lanczos",
			t.MaxSide,
			t.MaxSide,
		)
	}

	tmp := convert.Temp(path, t.Ext)

	output := append(append(make([]string, 0), t.Args...), "-update", "1", tmp)
	if _, err := renderIntact(
		ctx,
		&database.Picture{Location: path, Orientation: m.Orientation},
		chain,
		output,
	); err != nil {
		os.Remove(tmp)

		return "", err
	}

	if t.Ext == ".jpg" {
		if err := addJPEGMeta(tmp, tiff, xmp); err != nil {
			os.Remove(tmp)

			return "", err
		}
	}

	out, err := convert.Finish(path, tmp, t.Ext, originals, false)
	if err != nil {
		return "", err
	}

	logger.Logtype("info", 1).
		Str(logger.StrFile, path).
		Str("target", out).
		Str("template", t.Name).
		Msg("Photos: converted")

	return out, nil
}

const xmpNamespace = "http://ns.adobe.com/xap/1.0/\x00"

// addJPEGMeta writes EXIF and XMP segments into a JPEG made by ffmpeg,
// after its JFIF segment. A block too big for a segment is left out.
func addJPEGMeta(path string, tiff, xmp []byte) error {
	var segs []byte

	if isTIFF(tiff) && len(tiff)+8 <= 0xFFFF {
		exif := append([]byte("Exif\x00\x00"), uprightTIFF(tiff)...)

		segs = append(segs, jpegSegment(0xE1, exif)...)
	}

	if len(xmp) > 0 && len(xmp)+len(xmpNamespace)+2 <= 0xFFFF {
		segs = append(segs, jpegSegment(0xE1, append([]byte(xmpNamespace), xmp...))...)
	}

	if len(segs) == 0 {
		return nil
	}

	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return fmt.Errorf("not a JPEG: %s", path)
	}

	at := 2
	if b[2] == 0xFF && b[3] == 0xE0 && len(b) > 6 {
		at = 4 + int(binary.BigEndian.Uint16(b[4:6]))
	}

	var out bytes.Buffer

	out.Grow(len(b) + len(segs))
	out.Write(b[:at])
	out.Write(segs)
	out.Write(b[at:])

	return os.WriteFile(path, out.Bytes(), 0o644)
}

func jpegSegment(marker byte, payload []byte) []byte {
	seg := make([]byte, 4, 4+len(payload))

	seg[0], seg[1] = 0xFF, marker
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))

	return append(seg, payload...)
}

func isTIFF(b []byte) bool {
	return len(b) > 8 && (string(b[:4]) == "II*\x00" || string(b[:4]) == "MM\x00*")
}

// uprightTIFF is a copy of the EXIF block with the orientation (IFD0 tag
// 0x0112) set to 1: the converted picture is turned already.
func uprightTIFF(tiff []byte) []byte {
	b := append([]byte(nil), tiff...)

	var bo binary.ByteOrder = binary.LittleEndian

	if b[0] == 'M' {
		bo = binary.BigEndian
	}

	ifd := int(bo.Uint32(b[4:8]))
	if ifd+2 > len(b) {
		return b
	}

	n := int(bo.Uint16(b[ifd:]))
	for iteration := range n {
		e := ifd + 2 + iteration*12
		if e+12 > len(b) {
			break
		}

		if bo.Uint16(b[e:]) == 0x0112 {
			bo.PutUint16(b[e+8:], 1)
		}
	}

	return b
}

// withoutThumbnail is a copy of the EXIF block without its small preview
// (IFD1), which shows another picture than the one it goes into.
func withoutThumbnail(tiff []byte) []byte {
	if !isTIFF(tiff) {
		return tiff
	}

	b := append([]byte(nil), tiff...)

	var bo binary.ByteOrder = binary.LittleEndian

	if b[0] == 'M' {
		bo = binary.BigEndian
	}

	ifd := int(bo.Uint32(b[4:8]))
	if ifd+2 > len(b) {
		return b
	}

	if next := ifd + 2 + int(bo.Uint16(b[ifd:]))*12; next+4 <= len(b) {
		bo.PutUint32(b[next:], 0)
	}

	return b
}
