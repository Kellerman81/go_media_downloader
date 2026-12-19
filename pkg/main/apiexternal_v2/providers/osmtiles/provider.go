// Package osmtiles loads map tiles for the photo maps from a tile server:
// OpenStreetMap's by default (photo_map_tiles), the German community's when
// that refuses. OpenStreetMap's tile usage policy asks for an identifying
// User-Agent and for caching: the client sends the app's, the caller keeps
// the tiles. OpenStreetMap answers a refused
// request with a picture saying so (status 200, header X-Blocked): that
// is ErrBlocked, not a tile.
package osmtiles

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
)

// DefaultURL is OpenStreetMap's tile server.
const DefaultURL = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"

// FallbackURL is the tile server used when OpenStreetMap's refuses (and
// photo_map_tiles is empty): the German OpenStreetMap community's.
const FallbackURL = "https://tile.openstreetmap.de/{z}/{x}/{y}.png"

// maxTile caps a tile's size (they are about 10-50 KB).
const maxTile = 2 << 20

// ErrBlocked: the tile server refuses this server's requests.
var ErrBlocked = errors.New("the tile server refuses the requests (X-Blocked)")

var client = sync.OnceValue(func() *base.BaseClient {
	return base.NewBaseClient(base.ClientConfig{
		Name:             "osmtiles",
		Timeout:          20 * time.Second,
		RateLimitCalls:   20,
		RateLimitSeconds: 1,
		UserAgent:        "go_media_downloader/photos (+https://github.com/Kellerman81/go_media_downloader)",
	})
})

// TileURL is the address of a tile on the server of the template (with
// {z}, {x} and {y}; "": OpenStreetMap's).
func TileURL(template string, z, x, y int) string {
	if template == "" {
		template = DefaultURL
	}

	return strings.NewReplacer("{z}", strconv.Itoa(z), "{x}", strconv.Itoa(x), "{y}", strconv.Itoa(y)).
		Replace(template)
}

// Tile is the image of a tile.
func Tile(ctx context.Context, template string, z, x, y int) ([]byte, error) {
	var img []byte

	err := client().MakeRequest(ctx, http.MethodGet, TileURL(template, z, x, y), nil, nil, func(resp *http.Response) error {
		if resp.Header.Get("X-Blocked") != "" {
			return ErrBlocked
		}

		b, err := io.ReadAll(io.LimitReader(resp.Body, maxTile))

		img = b

		return err
	})

	return img, err
}
