package api

import (
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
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
	address     string      // shown to copy (the apps' server addresses)
	link, label string      // a link after the text
	notice      string      // a provider's required notice, shown as is
	logo        string      // a provider's logo, before the text
	links       [][3]string // more links (address, label, icon) after the text
	icon        string      // a small icon before the title: an image address or Font Awesome classes
}

type helpSection struct {
	id, icon, title, intro string
	items                  []helpItem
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
				"Space pauses, ← and → jump 10 seconds, N and P go to the next or previous entry, M mutes, F switches to full screen, I shows information about the file. Speed, subtitles, quality and the sleep timer are in the player's buttons.",
			),
		},
		helpItem{
			title: t("Chromecast and AirPlay"),
			text: t(
				"The cast button in the player appears when the browser finds a Chromecast or a TV that can cast in your network: Chrome and Edge find them, Brave and Firefox don't. AirPlay to an Apple TV works in Safari on the Mac, iPhone and iPad. The info button next to them explains what your browser can do.",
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
				"My Account is split into sections at the top: login, messages, shared links, playback and apps. The address keeps the open one, so a bookmark opens it again.",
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
		for _, g := range groups {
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
					"Every folder is an album, and a group's main folders are albums as a whole. Filter by album, year, month, place, person, tag, content and camera, search by file, place, person or tag, and sort by date taken or recently added. The slider sets the picture size.",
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
				address: base + "/dav/" + davUploadDir,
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
	audiobookshelf := g.ServeAudiobookshelf && len(groupsOf(acc, "audiobook")) > 0
	if !g.ServeJellyfin && !g.ServeWebDAV && !g.ServeSubsonic && !audiobookshelf && !g.ServeOPDS && !g.ServeDLNA {
		return nil
	}

	s := helpSection{
		id:    "help-apps",
		icon:  "fa-mobile-screen",
		title: t("Apps and devices"),
		intro: t(
			"Your library in other apps: log in there with the same name and password as here. Watched state and playlists are the same everywhere.",
		),
	}

	add := func(on bool, address string, items ...helpItem) {
		if !on {
			return
		}

		for i := range items {
			items[i].address = address
		}

		s.items = append(s.items, items...)
	}

	add(
		g.ServeJellyfin,
		base+"/jellyfin",
		helpItem{
			title: t("Jellyfin app (phone, TV, browser)"),
			text:  t("Add a server, enter this address and log in with your name and password."),
		},
		helpItem{
			title: "Infuse",
			text: t(
				"Settings → Add Files → Jellyfin: enter this address, your name and password.",
			),
		},
		helpItem{
			title: "Swiftfin, Findroid",
			text: t(
				"Connect to a server with this address, then log in. Audiobooks are albums there: one entry per book, its parts in order.",
			),
		},
	)
	add(
		g.ServeWebDAV,
		base+"/dav",
		helpItem{
			title: t("VLC on the computer"),
			text: t(
				"Media → Open Network Stream, enter this address and log in when asked. A folder plays as a playlist, its folders as playlists inside it.",
			),
		},
		helpItem{
			title: t("VLC on iPhone and iPad, nPlayer, Infuse"),
			text: t(
				"Add a WebDAV server with this address, your name and password, then browse the folders.",
			),
		},
		helpItem{
			title: "macOS Finder",
			text: t(
				"Go → Connect to Server (⌘K), enter this address and log in: the folders open like a drive.",
			),
		},
		helpItem{
			title: "Windows Explorer",
			text: t(
				"Map network drive with this address. Windows refuses files over 50 MB there: play videos with VLC instead.",
			),
		},
	)
	add(
		g.ServeWebDAV && (acc.CanDownload() || acc.CanUpload()) && len(photoGroups(acc)) > 0,
		base+"/dav",
		helpItem{
			title: t("Pictures over WebDAV"),
			text: t(
				"With downloads allowed, your picture folders are there too (read-only). With uploads allowed, the folder Upload holds your album of each picture group: copy pictures into it from the Explorer, the Finder or a phone app such as PhotoSync, and they appear in Photos after a moment. Only there you can add, rename and delete.",
			),
		},
	)
	add(
		g.ServeSubsonic,
		base+"/subsonic",
		helpItem{
			title: "play:Sub, Substreamer, Amperfy, Symfonium",
			text: t(
				"Add a Subsonic server with this address, your name and password. Switch on the plain password (legacy) login in the app: the token login works only for the built-in admin.",
			),
		},
	)
	add(
		audiobookshelf,
		base+"/audiobookshelf",
		helpItem{
			title: t("Audiobookshelf app (Android, iPhone)"),
			text: t(
				"Add a server with this address and log in with your name and password. Your audiobooks with their covers; the listening position is the same as here, also for books downloaded to listen offline.",
			),
			links: [][3]string{{"https://www.audiobookshelf.org", "audiobookshelf.org", "fa-globe"}},
		},
		helpItem{
			title: t("Plappa, BookPlayer, NovelWave, ShelfPlayer, Lissen"),
			text: t(
				"Choose Audiobookshelf as the server type, enter this address and log in with your name and password. The app adds the rest of the address itself.",
			),
		},
	)
	add(
		g.ServeOPDS,
		base+"/opds",
		helpItem{
			title: "KOReader",
			text: t(
				"Search → OPDS catalog → +: enter a name, this address, your name and password.",
			),
		},
		helpItem{
			title: "Moon+ Reader, Librera, Thorium",
			text: t(
				"Add an OPDS catalog with this address, your name and password. The catalog has your books by group and author, the newest ones and a search.",
			),
		},
	)
	add(
		g.ServeDLNA,
		"",
		helpItem{
			title: t("TVs and players (DLNA)"),
			text: tf(
				"Open the TV’s media player or sources and pick “%s”, without a login. It shows the media of the account the admin chose, and the TV has to be in the same network as the server.",
				serverName(),
			),
		},
		helpItem{
			title: t("VLC (DLNA)"),
			text:  tf("Local Network → Universal Plug’n’Play → “%s”.", serverName()),
		},
	)

	return &s
}

// helpExamples is the table of what to type and what it finds.
// helpLinks are the links of an item, comma-separated, opening in a new
// tab.
func helpLinks(links [][3]string) gomponents.Node {
	if len(links) == 0 {
		return nil
	}

	nodes := make([]gomponents.Node, 0, 2*len(links))
	for i, l := range links {
		if i > 0 {
			nodes = append(nodes, gomponents.Text(", "))
		}

		nodes = append(nodes, html.A(html.Class("text-nowrap"), html.Href(l[0]), html.Target("_blank"),
			html.Rel("noopener noreferrer"), helpIcon(l[2], "1rem"), gomponents.Text(l[1])))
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
			icon = "fa-solid " + icon
		}

		return html.I(html.Class(icon+" fa-fw text-muted me-2"), html.Style("width:"+size),
			gomponents.Attr("aria-hidden", "true"))
	default:
		return html.Img(html.Src(icon), html.Alt(""), html.Class("me-2 rounded-1"),
			html.Style("width:"+size+";height:"+size+";object-fit:contain;vertical-align:-.2em"),
			gomponents.Attr("loading", "lazy"))
	}
}

func helpExamples(examples [][2]string) gomponents.Node {
	if len(examples) == 0 {
		return nil
	}

	rows := make([]gomponents.Node, 0, len(examples))
	for _, e := range examples {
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
	base := "http://" + c.Request.Host
	if requestIsHTTPS(c) {
		base = "https://" + c.Request.Host
	}

	sections := helpSections(accessOf(c), base)

	tabs := make([]pageTab, 0, len(sections))

	for _, s := range sections {
		items := make([]gomponents.Node, 0, len(s.items))
		for _, it := range s.items {
			items = append(items, html.Dt(html.Class("col-sm-3"), helpIcon(it.icon, "1.25rem"), gomponents.Text(it.title)),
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
				))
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
						html.I(html.Class("fa-solid "+s.icon+" me-2 text-primary")),
						gomponents.Text(s.title),
					),
					html.P(html.Class("text-muted"), gomponents.Text(s.intro)),
					html.Dl(html.Class("row mb-0"), gomponents.Group(items)),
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
