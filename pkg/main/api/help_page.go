package api

import (
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The Help page explains the pages every account uses (Library, Calendar,
// Add Media, My Account). It leaves out what the account can't do, so a
// viewing account isn't told about requests or downloads.

type helpItem struct {
	title, text string
	examples    [][2]string // what to type, what it finds
	address     string      // shown to copy (a server address)
	link, label string      // a link after the text
	notice      string      // a provider's required notice, shown as is
	logo        string      // a provider's logo, before the text
	links       [][3]string // more links (address, label, icon) after the text
	downloads   [][3]string // an app's downloads (address, platform, icon), helpDownload
	icon        string      // a small icon before the title: an image address or Font Awesome classes
}

type helpSection struct {
	id, icon, title, intro string
	items                  []helpItem
	services               []helpService   // the Apps tab's servers
	body                   gomponents.Node // shown instead of items
}

// helpSections are the sections for an account; base is the web
// interface's address (scheme://host) for the apps' addresses.
func helpSections(acc *userAccess, base string) []helpSection {
	when := func(on bool, items ...helpItem) []helpItem {
		if on {
			return items
		}

		return nil
	}

	library := helpSection{
		id:    "help-library",
		icon:  "fa-photo-film",
		title: t("Library"),
		intro: t(
			"The Library shows the movies, series, music, audiobooks and books of your media groups and plays them in the browser.",
		),
	}

	library.items = append(
		library.items,
		helpItem{
			title: t("Media groups"),
			text: t(
				"At the top you pick the media group. You see the groups the admin gave your account.",
			),
		},
		helpItem{
			title: t("Search"),
			text: t(
				"The search box looks in titles, artists, authors, the TV network, descriptions and translations in every language; for movies and series also in the cast. Parts of words count: star finds Starship too. Upper and lower case don't matter, except for umlauts and other letters beyond A to Z.",
			),
		},
		helpItem{
			title: t(
				"Combining words",
			),
			text: t(
				"Words separated by spaces must all match, in any order. OR and AND only work in capitals; a lowercase or is searched as a word. AND binds before OR.",
			),
			examples: [][2]string{
				{"star wars", t("both words, in any order")},
				{"star & wars", t("the same; & or AND joins words explicitly")},
				{"alien | predator", t("either of them; | or OR separates alternatives")},
				{`"star wars"`, t("exactly this phrase")},
				{"christmas -hallmark", t("christmas, but not hallmark; - excludes a word")},
				{
					`bravo hits | kuschelrock | "top 100"`,
					t("bravo and hits, or kuschelrock, or the phrase top 100"),
				},
			},
		},
		helpItem{
			title: t("Actors"),
			text: t(
				"Click an actor in the details of a title to see all titles with them: the chip above the grid shows the filter, its × shows everything again.",
			),
		},
		helpItem{
			title: t("Filter and order"),
			text: t(
				"Filter shows what is downloaded, missing or all, by genre, year, resolution and more. Order sorts by release, rating, recently added and more; the arrow button reverses it. ← and → turn the pages.",
			),
		},
		helpItem{
			title: t("Views"),
			text: t(
				"Covers, covers with descriptions or a list. Series can also be shown as single episodes, music by artist, and movies by collection, such as all movies of a film series.",
			),
		},
		helpItem{
			title: t("Continue and Next up"),
			text: t(
				"Continue lists what you started, Next up the next episode of the series you watch.",
			),
		},
		helpItem{
			title: t("Details"),
			text: t(
				"Click a cover for the details: description, cast, files, and the More tab with trailers and similar or recommended titles. Series list their episodes, albums and audiobooks their tracks: filter them by text or watched state and sort them.",
			),
		},
		helpItem{
			title: t("Playback"),
			text: t(
				"Play starts the player in the page, Shuffle plays in random order, and Play all plays everything the search finds. Your position is saved: the next time it continues there, on every device.",
			),
		},
		helpItem{
			title: t("Player keys"),
			text: t(
				"Space pauses, ← and → jump 10 seconds (or as set in My Account), N and P go to the next or previous entry, M mutes, F switches to full screen, I shows information about the file. Speed, subtitles, quality and the sleep timer are in the player's buttons.",
			),
		},
		helpItem{
			title: t("Chromecast and AirPlay"),
			text: t(
				"The cast button in the player appears when the browser finds a Chromecast or a TV that can cast in your network: Chrome and Edge find them, Brave and Firefox don't. AirPlay to an Apple TV works in Safari on the Mac, iPhone and iPad. The info button next to them explains what your browser can do.",
			),
		},
		helpItem{
			title: t("Party screen on the TV"),
			text: t(
				"The Chromecast button of the party screen shows it on a TV, with the music, the guests' code, the quiz and the karaoke lyrics. It needs Chrome or Edge on a computer. You can close the party screen meanwhile and go on using the page in the same tab, but don't reload or close it. The button next to it switches the sound between the TV and the computer.",
			),
		},
		helpItem{
			title: t("Equalizer"),
			text: t(
				"For music tracks the sliders button in the player opens the equalizer: choose a sound such as More bass, Rock or Voices, or move the ten sliders to set your own. It is remembered in your account and works in the browser's player; a Chromecast or AirPlay device plays the song without it. On iPhone and iPad it has its own switch, because music may stop there when the screen locks while the equalizer is on.",
			),
		},
		helpItem{
			title: t("Karaoke"),
			text: t(
				"For music tracks the microphone button in the player switches to karaoke: the song plays without the singing and the lyrics run along, word by word when the lyrics have times. The full-screen button shows them large, Esc ends it. When the admin set up an AI separation service, the first karaoke play of a song has it separated; that takes about as long as the song, and the player switches to the cleaner version by itself once it is ready, later plays use it at once.",
			),
		},
		helpItem{
			title: t("Watched state"),
			text: t(
				"A title played to the end counts as watched or heard. The eye button next to an entry marks it by hand; a green check shows it is watched, and clicking it takes the mark back.",
			),
		},
		helpItem{
			title: t("Favorites, playlists and saved views"),
			text: t(
				"Add to favorites and Add to a playlist are in the details of a title. Saved views keep the current search and filters under a name.",
			),
		},
		helpItem{
			title: t("Books"),
			text: t(
				"Read book opens EPUB and PDF books like an e-reader: tap or swipe the page’s left or right side, or use the arrow keys, to turn pages; the list button shows the contents, the bar below jumps. The page you are on is saved and opens again on every device.",
			),
		},
		helpItem{
			title: t("Random"),
			text:  t("Random opens a random entry that matches the search and filters."),
		},
	)
	library.items = append(library.items, when(
		acc.CanDownload(),
		helpItem{
			title: t("Download"),
			text:  t("Download saves a file or a whole title to your device."),
		},
	)...)
	library.items = append(library.items, when(
		acc.CanShare(),
		helpItem{
			title: t("Share links"),
			text: t(
				"Share in the details of a title, an album or a picture creates a link that works without a login, for a time you choose and with an optional password. My Account → Shared links lists your links and ends them early.",
			),
		},
	)...)
	library.items = append(library.items, when(
		acc.CanReport(),
		helpItem{
			title: t("Report a file"),
			text: t(
				"Is a file wrong (bad quality, wrong language or content)? Report it in the player. The admin gets the report, and you get a message when it is handled.",
			),
		},
	)...)
	library.items = append(library.items, when(
		acc.CanSearch(),
		helpItem{
			title: t("Search at the indexers"),
			text: t(
				"Search in the details looks for a missing title or episode at the indexers right away.",
			),
		},
	)...)

	calendar := helpSection{
		id:    "help-calendar",
		icon:  "fa-calendar-alt",
		title: t("Calendar"),
		intro: t(
			"The Calendar shows the release dates of the movies, episodes, albums, audiobooks and books in your lists.",
		),
	}

	calendar.items = append(
		calendar.items,
		helpItem{
			title: t("Views"),
			text: t(
				"Month shows a month, Agenda a list of the coming dates. Today, Previous and Next move through time.",
			),
		},
		helpItem{
			title: t("Filters"),
			text: t(
				"Pick the media type, media group and genre, or show only what is still missing.",
			),
		},
		helpItem{
			title: t("Marks"),
			text: t(
				"New marks what came out since yesterday, Overdue what is released but still missing.",
			),
		},
		helpItem{
			title: t("Details"),
			text: t(
				"Click an entry for its details. Titles that are downloaded open in the Library from there.",
			),
		},
		helpItem{
			title: t("Your own calendar"),
			text: t(
				"Download .ics saves the entries shown as a calendar file for Outlook, Google Calendar or Apple Calendar.",
			),
		},
	)
	calendar.items = append(calendar.items, when(
		acc.CanSearch(),
		helpItem{
			title: t("Search missing"),
			text: t(
				"Search all missing of this day and Search overdue look for missing titles at the indexers, one after the other.",
			),
		},
	)...)

	account := helpSection{
		id:    "help-account",
		icon:  "fa-user",
		title: t("My Account"),
		intro: t(
			"My Account holds your password, your e-mail address and the addresses for other apps.",
		),
	}

	account.items = append(
		account.items,
		helpItem{
			title: t("Password"),
			text:  t("Change your password there. Your other sessions are logged out."),
		},
		helpItem{
			title: t("Two-factor login"),
			text: t(
				"My Account → Security protects your login with a second step after the password: a code from an authenticator app on your phone, or a passkey (fingerprint, face or screen lock). Keep the recovery codes it shows: each signs you in once if you lose the phone. Apps such as Jellyfin or WebDAV still sign in with the password alone.",
			),
		},
		helpItem{
			title: t("Messages"),
			text: t(
				"The bell at the top shows your messages: requests approved or declined, requested titles downloaded, reports handled. In My Account you choose per kind whether it also comes by mail or as a push message to your phone (ntfy, Pushover or Telegram, when the admin set one up).",
			),
		},
	)
	account.items = append(account.items, when(
		!acc.Admin(),
		helpItem{
			title: t("Contact the admin"),
			text: t(
				"My Account → Messages → Contact the admin sends the admin a message with a reason (a problem, a wish, a question). The admin's answer comes as a message and shows below your message there; you can answer it again.",
			),
		},
	)...)
	account.items = append(
		account.items,
		helpItem{
			title: t("Sections"),
			text: t(
				"My Account is split into sections at the top: login, security, messages, shared links, playback and apps. The address keeps the open one, so a bookmark opens it again.",
			),
		},
		helpItem{
			title: t("Playback and subtitles"),
			text: t(
				"Playback sets the quality the player starts with, at home and on the go, and the look of subtitles: colour, size, position, and whether they are burned into the picture (then they show on a Chromecast or Apple TV too).",
			),
		},
		helpItem{
			title: t("Theme and language"),
			text: t(
				"The account menu at the top right switches between light and dark and sets the language. Both are saved with your account.",
			),
		},
	)
	account.items = append(account.items, when(
		acc.CanUseApps(),
		helpItem{
			title: t("Apps and devices"),
			text: t(
				"Apps and devices lists the addresses for Jellyfin apps, WebDAV (VLC, Infuse), Subsonic, OPDS and DLNA. Log in there with the same name and password: watched state and playlists are the same as here.",
			),
		},
	)...)

	sections := []helpSection{library}

	if groups := photoGroups(acc); len(groups) > 0 {
		upload := false
		for groupIndex := range groups {
			g := groups[groupIndex]

			upload = upload || photoCanUpload(acc, g)
		}

		sections = append(sections, helpPhotos(acc, upload, base))
	}

	if len(gameGroups(acc)) > 0 {
		sections = append(sections, helpGames(acc))
	}

	sections = append(sections, calendar)

	if acc.CanRequest() {
		add := helpSection{
			id:    "help-add",
			icon:  "fa-plus",
			title: t("Add Media"),
			intro: t(
				"Add Media finds movies, series, music, audiobooks and books at the metadata providers and adds them to your lists.",
			),
		}

		add.items = append(
			add.items,
			helpItem{
				title: t("Find"),
				text: t(
					"Pick the kind, then search by title or by ID (IMDb, TVDB, Audible ASIN). Titles already in a list of the media group are marked.",
				),
			},
			helpItem{
				title: t("Add"),
				text: t(
					"Choose the list and add the match. The title is then searched and downloaded by itself.",
				),
			},
		)

		if acc.Admin() {
			add.items = append(
				add.items,
				helpItem{
					title: t("Whole catalogues and manual entries"),
					text: t(
						"Artists and authors can be added with all or selected albums, books or audiobooks. Titles no provider knows can be added by hand with their details.",
					),
				},
			)
		} else {
			add.items = append(
				add.items,
				helpItem{
					title: t("Requests"),
					text: t(
						"What you add is a request: the title is added to the list but only searched once an admin approves it. You get a message when it is approved or declined and when it is downloaded.",
					),
				},
			)
		}

		sections = append(sections, add)
	}

	sections = append(sections, account)

	if apps := helpApps(acc, base); apps != nil {
		sections = append(sections, *apps)
	}

	return append(sections, helpFeedback(acc), helpCredits())
}

// projectURL is the project on GitHub, where problems and feature requests
// go (CONTRIBUTING.md).
const projectURL = "https://github.com/Kellerman81/go_media_downloader"

// helpFeedback is the section on problems, wishes and responsible use:
// admins go to the GitHub project, accounts to their admin.
func helpFeedback(acc *userAccess) helpSection {
	s := helpSection{
		id:    "help-feedback",
		icon:  "fa-comments",
		title: t("Problems and wishes"),
	}

	if !acc.Admin() {
		s.intro = t("This server is run by its admin: tell them about problems and wishes.")
		s.items = []helpItem{
			{
				title: t("Contact the admin"),
				text: t(
					"On My Account, Messages, Contact the admin sends a message to the admins. Say what you did, what happened and on which title.",
				),
				link:  "/account",
				label: t("My Account"),
			},
		}

		return s
	}

	s.intro = t(
		"Problems and feature requests go to the GitHub project of go_media_downloader. Search the existing issues and the wiki first.",
	)
	s.items = []helpItem{
		{
			title: t("Report a problem"),
			text: t(
				"Open an issue with the bug report template: what happened and what you expected, the steps, the version (bottom of the page), the logs and the part of the config that matters.",
			),
			link:  projectURL + "/issues/new?template=bug_report.md",
			label: t("New bug report"),
		},
		{
			title: t("Logs"),
			text: t(
				"System, Log Viewer: downloader and errors for jobs, searches and downloads; media_player, media_photos, media_books and media_games for playing and viewing problems, with the file. Download shows what you send. Remove API keys, passwords and tokens from everything you post.",
			),
			link:  "/admin/logviewer",
			label: t("Log Viewer"),
		},
		{
			title: t("Request a feature"),
			text: t(
				"Open an issue with the feature request template: what you want to do and why, with a real example.",
			),
			link:  projectURL + "/issues/new?template=feature_request.md",
			label: t("New feature request"),
		},
		{
			title: t("Security problems"),
			text:  t("Report them privately to the project, not in a public issue."),
			link:  projectURL + "/security/advisories/new", label: t("Report privately"),
		},
		{
			title: t("Responsible use"),
			text: t(
				"The program hosts and links no media: it uses the services, indexers and download clients you set up. Use them by their rules with your own keys and accounts, keep their limits, and only download what you may. What you do with it is your responsibility.",
			),
			link:  projectURL + "/blob/main/DISCLAIMER.md",
			label: t("Read the disclaimer"),
		},
	}

	return s
}

// helpPhotos is the Photos page's section; upload: the account may upload
// into one of its picture groups.
func helpPhotos(acc *userAccess, upload bool, base string) helpSection {
	s := helpSection{
		id:    "help-photos",
		icon:  "fa-images",
		title: t("Photos"),
		intro: t("Photos shows the pictures of the picture groups the admin shared with you."),
		items: []helpItem{
			{
				title: t("Albums and filters"),
				text: t(
					"Every folder is an album, and a group's main folders are albums as a whole. Filter by album, year, month, place, person, tag, content, camera and resolution, show only favorites or panoramas, search by file, place, person or tag, and sort by date taken or recently added. The slider sets the picture size.",
				),
			},
			{
				title: t("Viewing"),
				text: t(
					"Click a picture to open it: ← and → go through the pictures, Space starts the slideshow, I shows the details (date, place, camera, persons, tags), F marks it as favorite, Esc closes it.",
				),
			},
		},
	}

	if acc.CanShare() {
		s.items = append(s.items, helpItem{
			title: t("Sharing pictures"),
			text: t(
				"Share view creates a link to the pictures the filters show now (pictures added later included), Select and Share to chosen pictures. A link can end after a day up to 90 days, have a password and allow downloading the originals.",
			),
		})
	}

	if acc.CanDownload() {
		s.items = append(s.items, helpItem{
			title: t("Download"),
			text:  t("Download the original saves the picture as it was taken."),
		})
	}

	if !acc.CanSeePhotoInfo() {
		s.items = append(s.items, helpItem{
			title: t("Place and camera"),
			text: t(
				"Your account doesn't show where and with which camera a picture was taken: these details, the map and the filters for them are left out.",
			),
		})
	}

	if acc.CanEditPhotos() {
		s.items = append(s.items, helpItem{
			title: t("Editing pictures"),
			text: t(
				"The pen button of an opened picture starts the editor (crop, resize, red eyes); the film button of a live photo saves one of its frames. Both save a new picture next to the original, which stays as it is.",
			),
		})
	}

	if upload {
		s.items = append(s.items, helpItem{
			title: t("Uploading pictures"),
			text: t(
				"Upload puts pictures or a whole folder (its subfolders kept) into your own album of the picture group, optionally into a subfolder. Up to 512 MB per picture; they show up after a short scan.",
			),
		})

		if g := config.GetSettingsGeneral(); g.ServeWebDAV && acc.CanUseApps() {
			s.items = append(s.items, helpItem{
				title: t("Uploading from the computer or phone"),
				text: t(
					"Over WebDAV your album is the folder Upload: see the section Apps and devices.",
				),
				address: logger.JoinStrings(base, "/dav/"+davUploadDir),
			})
		}
	}

	return s
}

// helpGames is the Games page's section.
func helpGames(acc *userAccess) helpSection {
	s := helpSection{
		id:    "help-games",
		icon:  "fa-gamepad",
		title: t("Games"),
		intro: t(
			"Games lists the games of your game collections. Many of them play right in the browser; the others can be downloaded for an emulator or the real system.",
		),
		items: []helpItem{
			{
				title: t("Finding games"),
				text: t(
					"Pick the system, search by title, and show favorites only. A play mark on the cover means the game runs in the browser. Other regions, revisions and hacks are under the game's other versions.",
				),
			},
			{
				title: t("Playing"),
				text: t(
					"Play opens the emulator on a page of its own; click Start (browsers allow sound only after a click). The bar at the bottom has full screen, the volume, save and load states and the control settings. DOS games start in DOSBox; when a game has several programs, pick the one to start.",
				),
			},
			{
				title: t("Controls"),
				text: t(
					"A gamepad works as soon as you press a button on it. On the keyboard: the arrow keys are the D-pad, Z and X are A and B, A and S are X and Y, Enter is Start, V is Select, Q and E are L and R, Tab and R are L2 and R2. The control settings in the emulator's bar change them.",
				),
			},
			{
				title: t("ScummVM and Windows games"),
				text: t(
					"ScummVM games play with ScummVM in the browser: it loads the game's files and the engine it needs on the first start, which can take a while. Windows games play with Boxedwine (Wine in the browser): 16- and 32-bit games with GDI or DirectDraw graphics, not those that need Direct3D or OpenGL. When a Windows game has several programs, the bar on top chooses the one to start. Saved games of both stay in the browser.",
				),
			},
			{
				title: t("Not playable in the browser"),
				text: t(
					"Some systems have no player in the browser, for example Apple IIGS. Their games can only be downloaded.",
				),
			},
			{
				title: t("When a game doesn't start"),
				text: t(
					"Reload the page with Ctrl+Shift+R. In Brave, switch off the shields for this site (the lion in the address bar). Some systems need a BIOS file that the admin adds.",
				),
			},
		},
	}

	if acc.CanDownload() {
		s.items = append(s.items, helpItem{
			title: t("Download"),
			text:  t("The download button saves the game file for an emulator on your device."),
		})
	}

	return s
}

// helpApps is the guide per app for the protocols that are on; nil for an
// account without the apps feature.
func helpApps(acc *userAccess, base string) *helpSection {
	g := config.GetSettingsGeneral()

	if !acc.CanUseApps() {
		return nil
	}

	// The account's groups by library type ("picture" for photos), as the
	// pages name them.
	mine := make(map[string][]string)
	lgs := groupsOf(acc)

	for lgIndex := range lgs {
		lg := lgs[lgIndex]

		mine[lg.Kind.Type] = append(mine[lg.Kind.Type], helpGroupName(&lg))
	}

	webdavPhotos := g.ServeWebDAV && (acc.CanDownload() || acc.CanUpload())
	if webdavPhotos {
		items := photoGroups(acc)
		for itemIndex := range items {
			n := items[itemIndex]

			mine["picture"] = append(
				mine["picture"],
				collectionDisplayName(
					config.GetSettingsPicture(logger.JoinStrings(config.PicturePrefix, n)),
					n,
				),
			)
		}
	}

	services := []helpService{
		{
			id:      "jellyfin",
			on:      g.ServeJellyfin,
			icon:    "fa-circle-play",
			title:   "Jellyfin",
			address: logger.JoinStrings(base, "/jellyfin"),
			types:   []string{"movie", "series", "album", "audiobook"},
			text: t(
				"Movies, series, music and audiobooks with covers, watched state and playlists, in the Jellyfin apps and apps that speak to a Jellyfin server.",
			),
			apps: []helpItem{
				{
					title: t("Jellyfin app (phone, TV, browser)"),
					text: t(
						"Add a server, enter this address and log in with your name and password.",
					),
					downloads: [][3]string{
						helpDownload(
							"win",
							"https://github.com/jellyfin/jellyfin-desktop/releases/latest",
						),
						helpDownload(
							"mac",
							"https://github.com/jellyfin/jellyfin-desktop/releases/latest",
						),
						helpDownload(
							"linux",
							"https://flathub.org/apps/org.jellyfin.JellyfinDesktop",
						),
						helpDownload("ios", "https://apps.apple.com/app/id1480192618"),
						helpDownload(
							"android",
							"https://play.google.com/store/apps/details?id=org.jellyfin.mobile",
						),
						{
							"https://jellyfin.org/downloads/clients/",
							t("All Jellyfin apps"),
							"fa-globe",
						},
					},
				},
				{
					title: "Infuse",
					text: t(
						"Settings → Add Files → Jellyfin: enter this address, your name and password.",
					),
					downloads: [][3]string{
						helpDownload("mac", "https://apps.apple.com/app/id1136220934"),
						helpDownload("ios", "https://apps.apple.com/app/id1136220934"),
					},
				},
				{
					title: "Swiftfin, Findroid, Streamyfin, Fladder",
					text: t(
						"Connect to a server with this address, then log in. Audiobooks are albums there: one entry per book, its parts in order.",
					),
					downloads: [][3]string{
						helpDownloadNamed(
							"ios",
							"Swiftfin",
							"https://apps.apple.com/app/id1604098728",
						),
						helpDownloadNamed(
							"android",
							"Findroid",
							"https://play.google.com/store/apps/details?id=dev.jdtech.jellyfin",
						),
						helpDownloadNamed(
							"ios",
							"Streamyfin",
							"https://apps.apple.com/app/id6593660679",
						),
						helpDownloadNamed(
							"android",
							"Streamyfin",
							"https://play.google.com/store/apps/details?id=com.fredrikburmester.streamyfin",
						),
						helpDownloadNamed(
							"android",
							"Fladder",
							"https://play.google.com/store/apps/details?id=nl.jknaapen.fladder",
						),
						{
							"https://github.com/DonutWare/Fladder/releases/latest",
							"Fladder (Windows, macOS, Linux)",
							"fa-desktop",
						},
					},
				},
				{
					title: t("Finamp (music)"),
					text: t(
						"Log in with this address, your name and password and choose a music group. Albums and playlists can be downloaded to play offline.",
					),
					downloads: [][3]string{
						helpDownload("ios", "https://apps.apple.com/app/id1574922594"),
						helpDownload(
							"android",
							"https://play.google.com/store/apps/details?id=com.unicornsonlsd.finamp",
						),
					},
				},
			},
		},
		{
			id:      "subsonic",
			on:      g.ServeSubsonic,
			icon:    "fa-compact-disc",
			title:   "Subsonic",
			address: logger.JoinStrings(base, "/subsonic"),
			types:   []string{"album"},
			text:    t("Your music in music player apps, with playlists and favorites."),
			apps: []helpItem{{
				title: "play:Sub, Substreamer, Amperfy, Narjo, Symfonium, Ultrasonic, Tempo",
				text: t(
					"Add a Subsonic server with this address, your name and password. Switch on the plain password (legacy) login in the app: the token login works only for the built-in admin.",
				),
				downloads: [][3]string{
					helpDownloadNamed("ios", "play:Sub", "https://apps.apple.com/app/id955329386"),
					helpDownloadNamed(
						"ios",
						"Substreamer",
						"https://apps.apple.com/app/id1012991665",
					),
					helpDownloadNamed(
						"android",
						"Substreamer",
						"https://play.google.com/store/apps/details?id=com.ghenry22.substream2",
					),
					helpDownloadNamed("ios", "Amperfy", "https://apps.apple.com/app/id1530145038"),
					helpDownloadNamed("mac", "Amperfy", "https://apps.apple.com/app/id1530145038"),
					helpDownloadNamed("ios", "Narjo", "https://apps.apple.com/app/id6748359006"),
					helpDownloadNamed(
						"android",
						"Symfonium",
						"https://play.google.com/store/apps/details?id=app.symfonik.music.player",
					),
					helpDownloadNamed(
						"android",
						"Ultrasonic",
						"https://play.google.com/store/apps/details?id=org.moire.ultrasonic",
					),
					{
						"https://f-droid.org/packages/com.cappielloantonio.notquitemy.tempo/",
						"Tempo (Android, F-Droid)",
						"fa-brands fa-android",
					},
					{
						"https://github.com/eddyizm/tempus/releases/latest",
						"Tempus (Android, GitHub)",
						"fa-brands fa-android",
					},
				},
			}, {
				title: t("Feishin, Supersonic (computer)"),
				text: t(
					"Add a Subsonic server with this address, your name and password. Switch on the plain password (legacy) login in the app: the token login works only for the built-in admin.",
				),
				downloads: [][3]string{
					helpDownloadNamed(
						"win",
						"Feishin",
						"https://github.com/jeffvli/feishin/releases/latest",
					),
					helpDownloadNamed(
						"mac",
						"Feishin",
						"https://github.com/jeffvli/feishin/releases/latest",
					),
					helpDownloadNamed(
						"linux",
						"Feishin",
						"https://flathub.org/apps/org.jeffvli.feishin",
					),
					helpDownloadNamed(
						"win",
						"Supersonic",
						"https://github.com/dweymouth/supersonic/releases/latest",
					),
					helpDownloadNamed(
						"mac",
						"Supersonic",
						"https://github.com/dweymouth/supersonic/releases/latest",
					),
					helpDownloadNamed(
						"linux",
						"Supersonic",
						"https://flathub.org/apps/io.github.dweymouth.supersonic",
					),
				},
			}},
		},
		{
			id:      "audiobookshelf",
			on:      g.ServeAudiobookshelf,
			icon:    "fa-headphones",
			title:   "Audiobookshelf",
			address: logger.JoinStrings(base, "/audiobookshelf"),
			types:   []string{"audiobook"},
			text: t(
				"Your audiobooks in audiobook apps, with the listening position of this site, also offline.",
			),
			apps: []helpItem{
				{
					title: t("Audiobookshelf app (Android, iPhone)"),
					text: t(
						"Add a server with this address and log in with your name and password. Your audiobooks with their covers; the listening position is the same as here, also for books downloaded to listen offline.",
					),
					links: [][3]string{
						{"https://www.audiobookshelf.org", "audiobookshelf.org", "fa-globe"},
					},
					downloads: [][3]string{
						helpDownload(
							"android",
							"https://play.google.com/store/apps/details?id=com.audiobookshelf.app",
						),
						{
							"https://testflight.apple.com/join/wiic7QIW",
							t("iPhone / iPad (beta, TestFlight)"),
							"fa-brands fa-app-store-ios",
						},
					},
				},
				{
					title: "Plappa, BookPlayer, NovelWave, ShelfPlayer, Prologue, AudioBooth, Absorb, Fable Frog, Lissen, yaabsa",
					text: t(
						"Choose Audiobookshelf as the server type, enter this address and log in with your name and password. The app adds the rest of the address itself.",
					),
					downloads: [][3]string{
						helpDownloadNamed(
							"ios",
							"Plappa",
							"https://apps.apple.com/app/id6475201956",
						),
						helpDownloadNamed(
							"ios",
							"BookPlayer",
							"https://apps.apple.com/app/id1138219998",
						),
						helpDownloadNamed(
							"ios",
							"NovelWave",
							"https://apps.apple.com/app/id6720100886",
						),
						helpDownloadNamed(
							"ios",
							"ShelfPlayer",
							"https://apps.apple.com/app/id6475221163",
						),
						helpDownloadNamed(
							"ios",
							"Prologue",
							"https://apps.apple.com/app/id1459223267",
						),
						helpDownloadNamed(
							"ios",
							"AudioBooth",
							"https://apps.apple.com/app/id6753017503",
						),
						helpDownloadNamed(
							"ios",
							"Absorb",
							"https://apps.apple.com/app/id6760673498",
						),
						helpDownloadNamed(
							"ios",
							"Fable Frog",
							"https://apps.apple.com/app/id6760953386",
						),
						helpDownloadNamed(
							"android",
							"Lissen",
							"https://play.google.com/store/apps/details?id=org.grakovne.lissen",
						),
						helpDownloadNamed(
							"android",
							"yaabsa",
							"https://play.google.com/store/apps/details?id=de.vito0912.yaabsa",
						),
						helpDownloadNamed(
							"win",
							"yaabsa",
							"https://github.com/Vito0912/yaabsa/releases/latest",
						),
						helpDownloadNamed(
							"linux",
							"yaabsa",
							"https://github.com/Vito0912/yaabsa/releases/latest",
						),
					},
				},
			},
		},
		{
			id:      "opds",
			on:      g.ServeOPDS,
			icon:    "fa-book",
			title:   "OPDS",
			address: logger.JoinStrings(base, "/opds"),
			types:   []string{"book", "comic"},
			text: t(
				"Your books and comics in reader apps: by group and author, the newest ones and a search.",
			),
			apps: []helpItem{
				{
					title: "KOReader",
					text: t(
						"Search → OPDS catalog → +: enter a name, this address, your name and password.",
					),
					downloads: [][3]string{
						helpDownload(
							"linux",
							"https://github.com/koreader/koreader/releases/latest",
						),
						{
							"https://f-droid.org/packages/org.koreader.launcher.fdroid/",
							t("Android (F-Droid)"),
							"fa-brands fa-android",
						},
						{
							"https://github.com/koreader/koreader/releases/latest",
							t("E-readers (Kindle, Kobo, PocketBook)"),
							"fa-book-open",
						},
					},
				},
				{
					title: "Readest",
					text: t(
						"Add an OPDS catalog with this address, your name and password. The catalog has your books by group and author, the newest ones and a search.",
					),
					downloads: [][3]string{
						helpDownload("win", "https://github.com/readest/readest/releases/latest"),
						helpDownload("mac", "https://github.com/readest/readest/releases/latest"),
						helpDownload("linux", "https://flathub.org/apps/com.bilingify.readest"),
						helpDownload("ios", "https://apps.apple.com/app/id6738622779"),
						helpDownload(
							"android",
							"https://play.google.com/store/apps/details?id=com.bilingify.readest",
						),
					},
				},
				{
					title: "Moon+ Reader, Librera, PocketBook, KyBook 3, Panels, Thorium, Foliate",
					text: t(
						"Add an OPDS catalog with this address, your name and password. The catalog has your books by group and author, the newest ones and a search.",
					),
					downloads: [][3]string{
						helpDownloadNamed(
							"android",
							"Moon+ Reader",
							"https://play.google.com/store/apps/details?id=com.flyersoft.moonreader",
						),
						helpDownloadNamed(
							"android",
							"Librera",
							"https://play.google.com/store/apps/details?id=com.foobnix.pdf.reader",
						),
						helpDownloadNamed(
							"ios",
							"PocketBook",
							"https://apps.apple.com/app/id805488884",
						),
						helpDownloadNamed(
							"android",
							"PocketBook",
							"https://play.google.com/store/apps/details?id=com.obreey.reader",
						),
						helpDownloadNamed(
							"ios",
							"KyBook 3",
							"https://apps.apple.com/app/id1348198785",
						),
						helpDownloadNamed(
							"ios",
							"Panels",
							"https://apps.apple.com/app/id1236567663",
						),
						{
							"https://thorium.edrlab.org/",
							"Thorium (Windows, macOS, Linux)",
							"fa-desktop",
						},
						helpDownloadNamed(
							"linux",
							"Foliate",
							"https://flathub.org/apps/com.github.johnfactotum.Foliate",
						),
					},
				},
			},
		},
		{
			id:    "dlna",
			on:    g.ServeDLNA,
			icon:  "fa-tv",
			title: "DLNA",
			types: []string{"movie", "series", "album", "audiobook"},
			text: t(
				"Movies, series, music and audiobooks on TVs and players in your home network, without a login: they show the media of the account the admin chose.",
			),
			apps: []helpItem{
				{title: t("TVs and players (DLNA)"), text: tf(
					"Open the TV’s media player or sources and pick “%s”, without a login. It shows the media of the account the admin chose, and the TV has to be in the same network as the server.",
					serverName(),
				)},
				{
					title: t("VLC (DLNA)"),
					text:  tf("Local Network → Universal Plug’n’Play → “%s”.", serverName()),
					downloads: [][3]string{
						helpDownload("win", "https://www.videolan.org/vlc/"),
						helpDownload("mac", "https://www.videolan.org/vlc/"),
						helpDownload("linux", "https://www.videolan.org/vlc/"),
						helpDownload("ios", "https://apps.apple.com/app/id650377962"),
						helpDownload(
							"android",
							"https://play.google.com/store/apps/details?id=org.videolan.vlc",
						),
					},
				},
				{
					title: "BubbleUPnP",
					text: tf(
						"Library → choose “%s” as the media server, without a login. It can also send to TVs and Chromecast.",
						serverName(),
					),
					downloads: [][3]string{
						helpDownload(
							"android",
							"https://play.google.com/store/apps/details?id=com.bubblesoft.android.bubbleupnp",
						),
					},
				},
				{
					title: "Kodi",
					text: tf(
						"Videos or Music → Files → Add source → Browse → UPnP devices → “%s”.",
						serverName(),
					),
					downloads: [][3]string{
						helpDownload(
							"android",
							"https://play.google.com/store/apps/details?id=org.xbmc.kodi",
						),
						helpDownload("linux", "https://flathub.org/apps/tv.kodi.Kodi"),
						{"https://kodi.tv/download/", t("All Kodi downloads"), "fa-globe"},
					},
				},
			},
		},
		{
			id:      "webdav",
			on:      g.ServeWebDAV,
			icon:    "fa-folder-open",
			title:   "WebDAV",
			address: logger.JoinStrings(base, "/dav"),
			types:   []string{"movie", "series", "album", "audiobook", "book", "comic", "picture"},
			text: t(
				"The folders of all your media as they are on the disk, for video players and file managers.",
			),
			apps: []helpItem{
				{
					title: t("VLC on the computer"),
					text: t(
						"Media → Open Network Stream, enter this address and log in when asked. A folder plays as a playlist, its folders as playlists inside it.",
					),
					downloads: [][3]string{
						helpDownload("win", "https://www.videolan.org/vlc/"),
						helpDownload("mac", "https://www.videolan.org/vlc/"),
						helpDownload("linux", "https://www.videolan.org/vlc/"),
					},
				},
				{
					title: t("VLC on iPhone and iPad, nPlayer, Infuse"),
					text: t(
						"Add a WebDAV server with this address, your name and password, then browse the folders.",
					),
					downloads: [][3]string{
						helpDownloadNamed("ios", "VLC", "https://apps.apple.com/app/id650377962"),
						helpDownloadNamed(
							"android",
							"VLC",
							"https://play.google.com/store/apps/details?id=org.videolan.vlc",
						),
						helpDownloadNamed(
							"ios",
							"nPlayer",
							"https://apps.apple.com/app/id1116905928",
						),
						helpDownloadNamed(
							"android",
							"nPlayer",
							"https://play.google.com/store/apps/details?id=com.newin.nplayer.pro",
						),
						helpDownloadNamed(
							"ios",
							"Infuse",
							"https://apps.apple.com/app/id1136220934",
						),
					},
				},
				{
					title: "Owlfiles, FE File Explorer, Cyberduck, WinSCP",
					text: t(
						"Add a WebDAV server with this address, your name and password, then browse the folders.",
					),
					downloads: webdavFileAppDownloads(),
				},
				{
					title: "macOS Finder",
					text: t(
						"Go → Connect to Server (⌘K), enter this address and log in: the folders open like a drive.",
					),
				},
				{title: "Windows Explorer", text: t(
					"Map network drive with this address. Windows refuses files over 50 MB there: play videos with VLC instead.",
				)},
			},
		},
	}

	if webdavPhotos && len(mine["picture"]) > 0 {
		last := &services[len(services)-1]

		last.apps = append(last.apps, helpItem{
			title: t("Pictures over WebDAV"),
			text: logger.JoinStrings(t(
				"With downloads allowed, your picture folders are there too (read-only). With uploads allowed, the folder Upload holds your album of each picture group: copy pictures into it from the Explorer, the Finder or a phone app such as PhotoSync, and they appear in Photos after a moment. Only there you can add, rename and delete.",
			), " ", t("In PhotoSync turn on Preserve File Dates (settings of the WebDAV target): pictures without a date of their own, such as those saved from a messenger, then keep the date they were taken instead of the upload time.")),
			downloads: photoSyncDownloads(),
		})
	}

	// Only servers that are on and serve something of the account's (DLNA
	// shows another account's media, so it stays).
	shown := services[:0]

	for serviceIndex := range services {
		sv := services[serviceIndex]
		if !sv.on {
			continue
		}

		var have []string

		typs := sv.types
		for typIndex := range typs {
			typ := typs[typIndex]
			if len(mine[typ]) > 0 {
				have = append(have, typ)
			}
		}

		if len(have) == 0 && sv.id != "dlna" {
			continue
		}

		if sv.id != "dlna" {
			sv.types = have
		}

		shown = append(shown, sv)
	}

	if len(shown) == 0 {
		return nil
	}

	return &helpSection{
		id:    "help-apps",
		icon:  "fa-mobile-screen",
		title: t("Apps and devices"),
		intro: t(
			"Your library in other apps: log in there with the same name and password as here. Watched state and playlists are the same everywhere.",
		),
		services: shown,
		body:     renderHelpApps(shown, mine),
	}
}

// helpService is a server the apps connect to: what it serves (library
// types, "picture") and the apps with their steps.
type helpService struct {
	id, icon, title, address, text string
	on                             bool
	types                          []string
	apps                           []helpItem
}

// helpAppOrder are the servers for each kind of media, the best fit first.
var helpAppOrder = []struct {
	typ      string
	services []string
}{
	{"movie", []string{"jellyfin", "dlna", "webdav"}},
	{"series", []string{"jellyfin", "dlna", "webdav"}},
	{"album", []string{"subsonic", "jellyfin", "dlna", "webdav"}},
	{"audiobook", []string{"audiobookshelf", "jellyfin", "dlna", "webdav"}},
	{"book", []string{"opds", "webdav"}},
	{"comic", []string{"opds", "webdav"}},
	{"picture", []string{"webdav"}},
}

// helpPlatforms are the platforms of app downloads: name and icon.
var helpPlatforms = map[string][2]string{
	"win":     {"Windows", "fa-brands fa-windows"},
	"mac":     {"macOS", "fa-brands fa-apple"},
	"linux":   {"Linux", "fa-brands fa-linux"},
	"ios":     {"iPhone / iPad", "fa-brands fa-app-store-ios"},
	"android": {"Android", "fa-brands fa-google-play"},
}

// helpDownload is a download of an app for a platform (win, mac, linux;
// ios and android link the store page).
func helpDownload(platform, url string) [3]string {
	p := helpPlatforms[platform]

	return [3]string{url, p[0], p[1]}
}

// helpDownloadNamed is it for one of several apps of an entry.
func helpDownloadNamed(platform, app, url string) [3]string {
	p := helpPlatforms[platform]

	return [3]string{url, logger.JoinStrings(app, " · ", p[0]), p[1]}
}

// photoSyncDownloads are the phone apps that upload photos to WebDAV
// (the help page, Photo sync in My account, a gallery's upload).
func photoSyncDownloads() [][3]string {
	return [][3]string{
		helpDownloadNamed("ios", "PhotoSync", "https://apps.apple.com/app/id415850124"),
		helpDownloadNamed(
			"android",
			"PhotoSync",
			"https://play.google.com/store/apps/details?id=com.touchbyte.photosync",
		),
		helpDownloadNamed("ios", "DavRoll", "https://apps.apple.com/app/id6783791146"),
		helpDownloadNamed("ios", "Pho", "https://apps.apple.com/app/id6451428709"),
		helpDownloadNamed("ios", "BackupFlow", "https://apps.apple.com/app/id6753620051"),
		helpDownloadNamed(
			"android",
			"FolderSync",
			"https://play.google.com/store/apps/details?id=dk.tacit.android.foldersync.lite",
		),
		helpDownloadNamed(
			"android",
			"EasySync",
			"https://play.google.com/store/apps/details?id=com.phpbg.easysync",
		),
	}
}

// webdavFileAppDownloads are file managers that browse and copy over
// WebDAV (the help page, a gallery's upload).
func webdavFileAppDownloads() [][3]string {
	return [][3]string{
		helpDownloadNamed(
			"ios",
			"Owlfiles",
			"https://apps.apple.com/app/id510282524",
		),
		helpDownloadNamed(
			"mac",
			"Owlfiles",
			"https://apps.apple.com/app/id510282524",
		),
		helpDownloadNamed(
			"android",
			"Owlfiles",
			"https://play.google.com/store/apps/details?id=com.skyjos.apps.fileexplorerfree",
		),
		helpDownloadNamed(
			"ios",
			"FE File Explorer",
			"https://apps.apple.com/app/id499470113",
		),
		helpDownloadNamed(
			"android",
			"FE File Explorer",
			"https://play.google.com/store/apps/details?id=com.skyjos.apps.fileexplorer",
		),
		helpDownloadNamed("win", "Cyberduck", "https://cyberduck.io/download/"),
		helpDownloadNamed("mac", "Cyberduck", "https://cyberduck.io/download/"),
		helpDownloadNamed("win", "WinSCP", "https://winscp.net/eng/download.php"),
	}
}

// helpDownloads are an app's downloads as small buttons.
func helpDownloads(links [][3]string) gomponents.Node {
	if len(links) == 0 {
		return nil
	}

	nodes := make([]gomponents.Node, 0, len(links))
	for lIndex := range links {
		l := &links[lIndex]

		icon := l[2]
		if !strings.Contains(icon, " ") {
			icon = logger.JoinStrings("fa-solid ", icon)
		}

		nodes = append(nodes, html.A(
			html.Class("btn btn-sm btn-outline-secondary py-0 px-2 text-nowrap"),
			html.Href(l[0]),
			html.Target("_blank"),
			html.Rel("noopener noreferrer"),
			html.I(
				html.Class(logger.JoinStrings(icon, " me-1")),
				gomponents.Attr("aria-hidden", "true"),
			),
			gomponents.Text(l[1]),
		))
	}

	return html.Div(html.Class("d-flex flex-wrap gap-1 mt-1"), gomponents.Group(nodes))
}

// helpTypeLabel is the name and icon of a library type ("picture": photos).
func helpTypeLabel(typ string) (string, string) {
	if typ == "picture" {
		return t("Photos"), "fa-images"
	}

	for libKindIndex := range libKinds {
		if libKinds[libKindIndex].Type == typ {
			return libKinds[libKindIndex].Label, libKinds[libKindIndex].Icon
		}
	}

	return typ, "fa-folder"
}

// helpGroupName is a group as the pages name it: its display name, else
// its name without the type's prefix.
func helpGroupName(g *libGroup) string {
	if d := groupDisplayName(g.Name); d != g.Name {
		return d
	}

	if s := strings.TrimPrefix(g.Name, g.Kind.Prefix); s != "" {
		return s
	}

	return g.Name
}

// renderHelpApps is the Apps tab: a table of which server fits which of the
// account's media, then a card per server with its address, what it
// serves and the apps' steps.
func renderHelpApps(services []helpService, mine map[string][]string) gomponents.Node {
	byID := make(map[string]*helpService)
	for serviceIndex := range services {
		byID[services[serviceIndex].id] = &services[serviceIndex]
	}

	rows := make([]gomponents.Node, 0, len(helpAppOrder))

	items := helpAppOrder
	for itemIndex := range items {
		o := items[itemIndex]
		if len(mine[o.typ]) == 0 {
			continue
		}

		links := make([]gomponents.Node, 0, len(o.services))

		ids := o.services
		for idIndex := range ids {
			id := ids[idIndex]
			sv := byID[id]

			if sv == nil || !slices.Contains(sv.types, o.typ) {
				continue
			}

			class := "btn btn-sm btn-outline-primary me-1 mb-1"
			if len(links) == 0 {
				class = "btn btn-sm btn-primary me-1 mb-1"
			}

			links = append(links, html.A(
				html.Class(class),
				html.Href(logger.JoinStrings("#help-app-", sv.id)),
				html.I(html.Class(logger.JoinStrings("fa-solid ", sv.icon, " me-1"))),
				gomponents.Text(sv.title),
			))
		}

		if len(links) == 0 {
			continue
		}

		label, icon := helpTypeLabel(o.typ)

		rows = append(rows, html.Tr(
			html.Td(
				html.Class("text-nowrap fw-semibold"),
				html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-2 text-primary"))),
				gomponents.Text(label),
			),
			html.Td(
				html.Class("small text-muted"),
				gomponents.Text(logger.JoinStringsSep(mine[o.typ], ", ")),
			),
			html.Td(gomponents.Group(links)),
		))
	}

	cards := make([]gomponents.Node, 0, len(services))

	for serviceIndex2 := range services {
		sv := &services[serviceIndex2]

		badges := make([]gomponents.Node, 0, len(sv.types))
		typs := sv.types

		for typIndex := range typs {
			typ := typs[typIndex]
			label, icon := helpTypeLabel(typ)

			badges = append(badges, html.Span(
				html.Class("badge rounded-pill bg-body-tertiary text-body border fw-normal"),
				html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-1"))),
				gomponents.Text(label),
			))
		}

		apps := make([]gomponents.Node, 0, 2*len(sv.apps))
		its := sv.apps

		for itIndex := range its {
			it := its[itIndex]

			apps = append(
				apps,
				html.Dt(html.Class("col-sm-4 fw-semibold"), gomponents.Text(it.title)),
				html.Dd(
					html.Class("col-sm-8"),
					gomponents.Text(it.text),
					helpLinks(it.links),
					helpDownloads(it.downloads),
				),
			)
		}

		address := html.Div(
			html.Class("small text-muted mb-2"),
			gomponents.Text(t("No address: the server shows up in your home network by itself.")),
		)
		if sv.address != "" {
			address = html.Div(
				html.Class("mb-2"),
				html.Span(
					html.Class("small text-muted me-2"),
					gomponents.Text(t("Server address")),
				),
				html.Code(html.Class("user-select-all"), gomponents.Text(sv.address)),
			)
		}

		cards = append(cards, html.Div(
			html.Class("card mb-3"),
			html.ID(logger.JoinStrings("help-app-", sv.id)),
			html.Div(
				html.Class("card-header d-flex flex-wrap align-items-center gap-2"),
				html.I(html.Class(logger.JoinStrings("fa-solid ", sv.icon, " text-primary"))),
				html.Strong(html.Class("me-2"), gomponents.Text(sv.title)),
				gomponents.Group(badges),
			),
			html.Div(
				html.Class("card-body"),
				html.P(html.Class("mb-2"), gomponents.Text(sv.text)),
				address,
				html.Dl(html.Class("row mb-0 small"), gomponents.Group(apps)),
			),
		))
	}

	return gomponents.Group([]gomponents.Node{
		gomponents.If(len(rows) > 0, gomponents.Group([]gomponents.Node{
			html.H5(html.Class("mt-2"), gomponents.Text(t("Which app for what"))),
			html.P(html.Class("small text-muted mb-2"), gomponents.Text(t(
				"Your media and the servers the apps connect to: the first one fits best. Click one for its address and the steps.",
			))),
			html.Div(html.Class("table-responsive mb-4"), html.Table(
				html.Class("table table-sm align-middle mb-0"),
				html.THead(html.Tr(
					html.Th(gomponents.Text(t("Media"))),
					html.Th(gomponents.Text(t("Your groups"))),
					html.Th(gomponents.Text(t("Apps"))),
				)),
				html.TBody(rows...),
			)),
		})),
		gomponents.Group(cards),
	})
}

// helpExamples is the table of what to type and what it finds.
// helpLinks are the links of an item, comma-separated, opening in a new
// tab.
func helpLinks(links [][3]string) gomponents.Node {
	if len(links) == 0 {
		return nil
	}

	nodes := make([]gomponents.Node, 0, 2*len(links))
	for linkIndex := range links {
		l := &links[linkIndex]

		if linkIndex > 0 {
			nodes = append(nodes, gomponents.Text(", "))
		}

		nodes = append(
			nodes,
			html.A(html.Class("text-nowrap"), html.Href(l[0]), html.Target("_blank"),
				html.Rel("noopener noreferrer"), helpIcon(l[2], "1rem"), gomponents.Text(l[1])),
		)
	}

	return html.Div(html.Class("mt-1"), gomponents.Group(nodes))
}

// helpIcon is a small icon before a name: an image (alt empty, the name
// follows) or Font Awesome classes ("fa-..."; solid unless they name a
// style); nil for none.
func helpIcon(icon, size string) gomponents.Node {
	switch {
	case icon == "":
		return nil
	case strings.HasPrefix(icon, "fa-"):
		if !strings.Contains(icon, " ") {
			icon = logger.JoinStrings("fa-solid ", icon)
		}

		return html.I(
			html.Class(logger.JoinStrings(icon, " fa-fw text-muted me-2")),
			html.Style(logger.JoinStrings("width:", size)),
			gomponents.Attr("aria-hidden", "true"),
		)

	default:
		return html.Img(
			html.Src(icon),
			html.Alt(""),
			html.Class("me-2 rounded-1"),
			html.Style(
				logger.JoinStrings(
					"width:",
					size,
					";height:",
					size,
					";object-fit:contain;vertical-align:-.2em",
				),
			),
			gomponents.Attr("loading", "lazy"),
		)
	}
}

func helpExamples(examples [][2]string) gomponents.Node {
	if len(examples) == 0 {
		return nil
	}

	rows := make([]gomponents.Node, 0, len(examples))
	for eIndex := range examples {
		e := &examples[eIndex]

		rows = append(
			rows,
			html.Tr(html.Td(html.Code(gomponents.Text(e[0]))), html.Td(gomponents.Text(e[1]))),
		)
	}

	return html.Table(
		html.Class("table table-sm mt-2 mb-0 w-auto"),
		html.THead(
			html.Tr(
				html.Th(gomponents.Text(t("You type"))),
				html.Th(gomponents.Text(t("It finds"))),
			),
		),
		html.TBody(rows...),
	)
}

// HelpPage explains the pages (GET /help).
func HelpPage(c *gin.Context) {
	base := logger.JoinStrings("http://", c.Request.Host)
	if requestIsHTTPS(c) {
		base = logger.JoinStrings("https://", c.Request.Host)
	}

	sections := helpSections(accessOf(c), base)
	if wiki := helpWikiTab(accessOf(c)); wiki != nil {
		sections = append(sections, *wiki)
	}

	tabs := make([]pageTab, 0, len(sections))

	for sectionIndex := range sections {
		s := sections[sectionIndex]
		items := make([]gomponents.Node, 0, len(s.items))
		its := s.items

		for itIndex := range its {
			it := its[itIndex]

			items = append(
				items,
				html.Dt(
					html.Class("col-sm-3"),
					helpIcon(it.icon, "1.25rem"),
					gomponents.Text(it.title),
				),
				html.Dd(
					html.Class("col-sm-9"),
					gomponents.If(
						it.address != "",
						html.Div(
							html.Class("mb-1"),
							html.Code(html.Class("user-select-all"), gomponents.Text(it.address)),
						),
					),
					gomponents.If(it.logo != "", html.Div(html.Class("mb-1"), html.Img(
						html.Src(it.logo), html.Alt(it.title), html.Style("height: 1rem"),
					))),
					gomponents.Text(it.text),
					helpLinks(it.links),
					gomponents.If(it.notice != "", html.Div(
						html.Class("small text-muted fst-italic"),
						gomponents.Text(it.notice),
					)),
					gomponents.If(it.link != "", html.Div(html.Class("mt-1"), html.A(
						html.Href(it.link),
						gomponents.If(
							strings.HasPrefix(it.link, "http"),
							gomponents.Group(
								[]gomponents.Node{
									html.Target("_blank"),
									html.Rel("noopener noreferrer"),
								},
							),
						),
						gomponents.Text(it.label),
					))),
					helpExamples(it.examples),
				),
			)
		}

		tabs = append(
			tabs,
			pageTab{
				id:    s.id,
				icon:  s.icon,
				label: s.title,
				body: gomponents.Group([]gomponents.Node{
					html.H4(
						html.Class("tab-title"),
						html.I(
							html.Class(
								logger.JoinStrings("fa-solid ", s.icon, " me-2 text-primary"),
							),
						),
						gomponents.Text(s.title),
					),
					html.P(html.Class("text-muted"), gomponents.Text(s.intro)),
					gomponents.If(
						s.body == nil,
						html.Dl(html.Class("row mb-0"), gomponents.Group(items)),
					),
					s.body,
				}),
			},
		)
	}

	renderPageIn(
		c,
		t("Help"),
		false,
		html.Div(
			html.Class("config-section-enhanced"),
			html.Style("max-width: 72rem"),
			renderEnhancedPageHeader(
				"fa-solid fa-circle-question",
				t("Help"),
				t("How the Library, the Calendar, Add Media and your account work."),
			),
			renderVerticalTabs(t("Sections"), tabs),
		),
	)
}
