package api

import (
	"net/http"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/gin-gonic/gin"
)

// photoPartyMax is how many pictures of an album the party screen gets.
const photoPartyMax = 300

// HandlePhotoParty serves the background of the player's party screen
// (/photos/party): the albums the account sees, or with ?album= the ids of
// an album's pictures in random order, without its videos.
func HandlePhotoParty(c *gin.Context) {
	acc := accessOf(c)

	if id := c.Query("album"); id != "" {
		a := albumByID(acc, id)
		if a == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": t("Unknown album")})

			return
		}

		q := albumQuery(acc, a, requestLanguage(c))
		where, args := q.where()

		args = append(args, new(photoPartyMax))

		rows := database.StructscanT[struct {
			ID       uint   `db:"id"`
			Location string `db:"location"`
		}](false, photoPartyMax, logger.JoinStrings(
			"select p.id, p.location from pictures p where ", where, " order by random() limit ?"), args...)
		ids := make([]uint, 0, len(rows))

		for i := range rows {
			if !photos.IsVideo(rows[i].Location) {
				ids = append(ids, rows[i].ID)
			}
		}

		c.JSON(http.StatusOK, gin.H{"ids": ids})

		return
	}

	out := make([]gin.H, 0)
	groups := photoGroups(acc)

	for groupIndex := range groups {
		albums := database.PictureAlbums(&groups[groupIndex], &acc.Name, new(acc.Admin()))
		for i := range albums {
			if albumVisible(acc, &albums[i]) {
				out = append(out, gin.H{"id": albums[i].ID, "name": albums[i].Name})
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{"albums": out})
}
