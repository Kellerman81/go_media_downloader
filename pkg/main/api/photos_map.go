package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/osmtiles"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/gin-gonic/gin"
)

// photoArea is the area filter of the grid (parameter area=south,west,north,east).
type photoArea struct {
	South, West, North, East float64
}

func photoAreaOf(s string) *photoArea {
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return nil
	}

	var f [4]float64

	for partIndex := range parts {
		v, err := strconv.ParseFloat(strings.TrimSpace(parts[partIndex]), 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return nil
		}

		f[partIndex] = v
	}

	a := photoArea{South: f[0], West: f[1], North: f[2], East: f[3]}
	if a.South > a.North || a.South < -90 || a.North > 90 || a.West < -180 || a.East > 180 {
		return nil
	}

	return &a
}

func (a *photoArea) String() string {
	f := func(v float64) string { return strconv.FormatFloat(math.Round(v*1e6)/1e6, 'f', -1, 64) }
	return logger.JoinStrings(f(a.South), ",", f(a.West), ",", f(a.North), ",", f(a.East))
}

// areaValue is the area as its parameter ("": none).
func areaValue(a *photoArea) string {
	if a == nil {
		return ""
	}

	return a.String()
}

// cond is the SQL condition of the area (pictures as p); an area across the
// date line has its west east of its east.
func (a *photoArea) cond() (string, []any) {
	if a.West > a.East {
		return "p.latitude between ? and ? and (p.longitude >= ? or p.longitude <= ?)",
			[]any{a.South, a.North, a.West, a.East}
	}

	return "p.latitude between ? and ? and p.longitude between ? and ?",
		[]any{a.South, a.North, a.West, a.East}
}

// photoCluster is a marker of the map: the pictures of a country, a place
// or a small area, at their middle.
type photoCluster struct {
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	Count   int     `json:"count"`
	Cover   uint    `json:"cover"`
	Label   string  `json:"label"`
	Country string  `json:"country,omitempty"`
	// The area the pictures cover (the filter a click sets).
	Area string `json:"area,omitempty"`
}

// photoMapLevel is how the map groups pictures at a zoom level: by
// country, by place, or by a grid of cells about 60 pixels wide.
func photoMapLevel(zoom int) string {
	switch {
	case zoom <= 4:
		return "country"
	case zoom <= 9:
		return "place"
	}

	return "grid"
}

// photoMapClusters are the markers of the query's pictures with a position
// at a zoom level, within view (nil: everywhere).
func photoMapClusters(q photoQuery, zoom int, view *photoArea) []photoCluster {
	where, args := q.where()

	where = logger.JoinStrings(where, " and p.latitude is not null and p.longitude is not null")

	if view != nil {
		c, a := view.cond()

		where = logger.JoinStrings(where, " and ", c)

		args = append(args, a...)
	}

	var group string

	switch photoMapLevel(zoom) {
	case "country":
		group = "p.country"
	case "place":
		group = "p.country, p.place"
	default:
		// Cells of about 60 of the map's 256-pixel tiles' pixels; the offset
		// keeps cast's rounding toward zero from doubling the cells at 0.
		cell := 360 / math.Pow(2, float64(min(zoom, 22))) * 60 / 256

		group = "cast((p.latitude + 90) / ? as int), cast((p.longitude + 180) / ? as int)"

		args = append(args, cell, cell)
	}

	type row struct {
		Lat, Lon                 float64
		Count                    int
		Cover                    uint
		Place, Country           string
		South, West, North, East float64
	}

	rows := database.StructscanT[row](
		false,
		0,
		logger.JoinStrings(
			`select avg(p.latitude) as lat, avg(p.longitude) as lon, count() as count, max(p.id) as cover,
			max(p.place) as place, max(p.country) as country,
			min(p.latitude) as south, min(p.longitude) as west, max(p.latitude) as north, max(p.longitude) as east
		from pictures p where `,
			where,
			` group by `,
			group,
			` order by count desc limit 2000`,
		),
		args...)

	out := make([]photoCluster, 0, len(rows))

	for rowIndex := range rows {
		r := rows[rowIndex]
		c := photoCluster{Lat: r.Lat, Lon: r.Lon, Count: r.Count, Cover: r.Cover, Label: r.Place}

		if photoMapLevel(zoom) == "country" && r.Country != "" {
			c.Label, c.Country = r.Country, r.Country
		} else {
			// A little around the pictures, so the edge ones are inside
			// despite rounding.
			const pad = 0.0005

			c.Area = (&photoArea{
				South: max(r.South-pad, -90), West: max(r.West-pad, -180),
				North: min(r.North+pad, 90), East: min(r.East+pad, 180),
			}).String()
		}

		if c.Label == "" {
			c.Label = logger.JoinStrings(strconv.FormatFloat(
				r.Lat,
				'f',
				3,
				64,
			), ", ", strconv.FormatFloat(
				r.Lon,
				'f',
				3,
				64,
			))
		}

		out = append(out, c)
	}

	return out
}

// HandlePhotoMap are the markers of the photo map (/photos/map: the
// grid's filters without area and country, zoom, view=south,west,north,east).
func HandlePhotoMap(c *gin.Context) {
	if !accessOf(c).CanSeePhotoInfo() {
		c.JSON(http.StatusForbidden, gin.H{"error": t("Your account may not see where pictures were taken.")})

		return
	}

	v := c.Request.URL.Query()
	v.Del("area")
	v.Del("country")

	q := photoQueryOf(v)

	q.Lang = requestLanguage(c)
	q.User = accName(accessOf(c))

	if !slices.Contains(photoGroups(accessOf(c)), q.Group) {
		c.JSON(http.StatusNotFound, gin.H{"error": t("Unknown picture group")})

		return
	}

	q.limitTo(accessOf(c))

	zoom, _ := strconv.Atoi(c.Query("zoom"))

	zoom = min(max(zoom, 0), 22)

	// The whole world for countries (few markers), else what is in view.
	var view *photoArea

	if photoMapLevel(zoom) != "country" {
		view = photoAreaOf(c.Query("view"))
	}

	c.JSON(
		http.StatusOK,
		gin.H{"level": photoMapLevel(zoom), "clusters": photoMapClusters(q, zoom, view)},
	)
}

// photoTileMaxAge is how long a cached map tile is used before it is
// loaded again (the tile usage policy's minimum).
const photoTileMaxAge = 7 * 24 * time.Hour

// photoTileBlockedLogged is when the last "tile server refuses" warning was
// logged (once an hour, not per tile).
var photoTileBlockedLogged atomic.Int64

// photoTileDefaultBlocked is until when OpenStreetMap's tile server is
// skipped after it refused a request (photo_map_tiles empty): the tiles
// come from osmtiles.FallbackURL meanwhile.
var photoTileDefaultBlocked atomic.Int64

// photoTileDir is the cache folder of the tile server's tiles (another
// server: other tiles).
func photoTileDir(template string) string {
	if template == "" {
		return filepath.Join(photos.CacheDir(), "tiles")
	}

	sum := sha256.Sum256([]byte(template))

	return filepath.Join(photos.CacheDir(), "tiles", hex.EncodeToString(sum[:6]))
}

// photoTileServers are the tile servers to ask, in order: the configured
// one; without one OpenStreetMap's, then the fallback (only the fallback
// for an hour after OpenStreetMap's refused).
func photoTileServers() []string {
	if g := config.GetSettingsGeneral(); g != nil && g.PhotoMapTiles != "" {
		return []string{g.PhotoMapTiles}
	}

	if time.Now().Unix() < photoTileDefaultBlocked.Load() {
		return []string{osmtiles.FallbackURL}
	}

	return []string{"", osmtiles.FallbackURL}
}

// HandlePhotoTile serves a map tile from the photo cache, loaded from the
// tile server (photo_map_tiles; OpenStreetMap's, or the fallback when that
// refuses) when missing. One older than a week is sent as it is and loaded
// again in the background (/photos/tile/:z/:x/:y.png).
func HandlePhotoTile(c *gin.Context) {
	z, errZ := strconv.Atoi(c.Param("z"))
	x, errX := strconv.Atoi(c.Param("x"))
	y, errY := strconv.Atoi(strings.TrimSuffix(c.Param("y"), ".png"))

	if errZ != nil || errX != nil || errY != nil || z < 0 || z > 19 || x < 0 || y < 0 ||
		x >= 1<<z ||
		y >= 1<<z {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	servers := photoTileServers()
	for serverIndex := range servers {
		server := servers[serverIndex]
		file := filepath.Join(
			photoTileDir(server),
			strconv.Itoa(z),
			strconv.Itoa(x),
			logger.JoinStrings(strconv.Itoa(y), ".png"),
		)

		fi, err := os.Stat(file)
		if err == nil && time.Since(fi.ModTime()) <= photoTileMaxAge {
			c.Header("Cache-Control", "private, max-age=604800")
			c.File(file)

			return
		}

		if err == nil {
			// An old map now beats a new one later: the next look gets that.
			refreshPhotoTile(server, file, z, x, y)
			c.Header("Cache-Control", "private, max-age=3600")
			c.File(file)

			return
		}

		img, terr := osmtiles.Tile(c.Request.Context(), server, z, x, y)
		if terr == nil && len(img) > 0 {
			keepPhotoTile(file, img)
			c.Header("Cache-Control", "private, max-age=604800")
			c.Data(http.StatusOK, http.DetectContentType(img), img)

			return
		}

		photoTileFailed(terr, server, z, x, y)
	}

	c.AbortWithStatus(http.StatusBadGateway)
}

// keepPhotoTile writes a tile into the photo cache.
func keepPhotoTile(file string, img []byte) {
	if os.MkdirAll(filepath.Dir(file), 0o755) == nil &&
		os.WriteFile(logger.JoinStrings(file, ".part"), img, 0o644) == nil {
		_ = os.Rename(logger.JoinStrings(file, ".part"), file)
	}
}

// photoTileFailed notes a tile server that refuses the requests: it is
// skipped for an hour (OpenStreetMap's) and logged once an hour.
func photoTileFailed(err error, server string, z, x, y int) {
	if !errors.Is(err, osmtiles.ErrBlocked) {
		return
	}

	if server == "" {
		photoTileDefaultBlocked.Store(time.Now().Add(time.Hour).Unix())
	}

	if last := photoTileBlockedLogged.Load(); time.Since(time.Unix(last, 0)) > time.Hour &&
		photoTileBlockedLogged.CompareAndSwap(last, time.Now().Unix()) {
		logger.Logtype("warn", 0).Err(err).Str("url", osmtiles.TileURL(server, z, x, y)).
			Msg("Photo map: the tile server refuses this server's requests")
	}
}

// photoTileRefreshing are the files being loaded again in the background.
var photoTileRefreshing sync.Map

// refreshPhotoTile loads an old tile again in the background; when that
// fails, the old one stays and the next request tries again.
func refreshPhotoTile(server, file string, z, x, y int) {
	if _, running := photoTileRefreshing.LoadOrStore(file, true); running {
		return
	}

	go func() {
		defer photoTileRefreshing.Delete(file)

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		img, err := osmtiles.Tile(ctx, server, z, x, y)
		if err != nil || len(img) == 0 {
			photoTileFailed(err, server, z, x, y)

			return
		}

		keepPhotoTile(file, img)
	}()
}
