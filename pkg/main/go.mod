module github.com/Kellerman81/go_media_downloader/pkg/main

go 1.26.0

require (
	github.com/DeanThompson/ginpprof v0.0.0-20260510063128-6416bbab1bfc //extend webserver with pprof tools
	github.com/alitto/pond/v2 v2.7.3 //worker pool
	github.com/antchfx/htmlquery v1.4.0 //xpath query for html
	github.com/bogem/id3v2/v2 v2.1.4 //id3v2 tag parser for mp3 files
	github.com/dgraph-io/ristretto/v2 v2.4.2 //memory cache
	github.com/fsnotify/fsnotify v1.10.1 //config watcher
	github.com/gin-gonic/gin v1.12.0 //web framework
	github.com/go-sql-driver/mysql v1.11.0 //MySQL/MariaDB as alternative database
	github.com/goccy/go-json v0.12.0 //json parser
	github.com/golang-migrate/migrate/v4 v4.20.1 //initialize db
	github.com/google/uuid v1.6.0 //uuid generation
	github.com/jmoiron/sqlx v1.4.0 //structscan for db
	github.com/mewkiz/flac v1.0.14 //flac audio parser
	github.com/mozillazg/go-unidecode v0.2.0 //unidecode tables
	github.com/nwaples/rardecode/v2 v2.4.6 //RAR archives (CBR comics)
	github.com/pelletier/go-toml/v2 v2.4.3 //toml config parser
	github.com/robfig/cron/v3 v3.0.1 //scheduler
	github.com/rs/zerolog v1.35.1 //logging
	github.com/yuin/goldmark v1.8.8 //markdown: the wiki on the help pages
	golang.org/x/net v0.65.0 //network utilities
	golang.org/x/oauth2 v0.38.0 //used for trakt api
	golang.org/x/sys v0.51.0 //used for diskspace
	golang.org/x/text v0.45.0 //text processing utilities
	gopkg.in/natefinch/lumberjack.v2 v2.2.1 //log file rotation
	maragu.dev/gomponents v1.4.0 //html component library
	maragu.dev/gomponents-htmx v0.6.1 //htmx integration for gomponents
	modernc.org/sqlite v1.64.0 //sqlite db driver
	rsc.io/qr v0.2.0 //QR codes (authenticator app setup)
)

require (
	github.com/stretchr/testify v1.12.1 // indirect; testing toolkit
	filippo.io/edwards25519 v1.2.0 // indirect
	github.com/antchfx/xpath v1.4.0 // indirect
	github.com/bytedance/gopkg v0.1.3 // indirect
	github.com/bytedance/sonic v1.15.0 // indirect
	github.com/bytedance/sonic/loader v0.5.0 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/cloudwego/base64x v0.1.6 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/gabriel-vasile/mimetype v1.4.12 // indirect
	github.com/gin-contrib/sse v1.1.0 // indirect
	github.com/go-playground/locales v0.14.1 // indirect
	github.com/go-playground/universal-translator v0.18.1 // indirect
	github.com/go-playground/validator/v10 v10.30.1 // indirect
	github.com/goccy/go-yaml v1.19.2 // indirect
	github.com/golang/groupcache v0.0.0-20210331224755-41bb18bfe9da // indirect
	github.com/icza/bitio v1.1.0 // indirect
	github.com/json-iterator/go v1.1.12 // indirect
	github.com/klauspost/cpuid/v2 v2.3.0 // indirect
	github.com/leodido/go-urn v1.4.0 // indirect
	github.com/mattn/go-colorable v0.1.14 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/modern-go/concurrent v0.0.0-20180306012644-bacd9c7ef1dd // indirect
	github.com/modern-go/reflect2 v1.0.2 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/quic-go/qpack v0.6.0 // indirect
	github.com/quic-go/quic-go v0.59.1 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/twitchyliquid64/golang-asm v0.15.1 // indirect
	github.com/ugorji/go/codec v1.3.1 // indirect
	go.mongodb.org/mongo-driver/v2 v2.5.0 // indirect
	golang.org/x/arch v0.22.0 // indirect
	golang.org/x/crypto v0.61.0 // bcrypt password hashes of web UI users
	google.golang.org/protobuf v1.36.11 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
)
