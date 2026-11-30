package innertube

import (
	"encoding/json"
	"testing"
)

// A playlist card as YouTube actually sends it on a channel's Playlists tab: the
// id and title sit at known paths, the thumbnail is a collectionThumbnail (not
// the single-thumbnail shape a video uses), and the video count rides in a badge
// overlaid on the picture. Trimmed from a live browse response for MKBHD.
const samplePlaylistLockup = `{
  "contentId": "PLBsP89CPrMeMV1oP42Zn2DrWpnFoSaufA",
  "contentType": "LOCKUP_CONTENT_TYPE_PLAYLIST",
  "contentImage": {
    "collectionThumbnailViewModel": {
      "primaryThumbnail": {
        "thumbnailViewModel": {
          "image": { "sources": [
            { "url": "https://i9.ytimg.com/s_p/PL.../landscape_mqdefault.jpg", "width": 320, "height": 180 },
            { "url": "https://i9.ytimg.com/s_p/PL.../landscape_maxresdefault.jpg", "width": 2560, "height": 1440 }
          ]},
          "overlays": [
            { "thumbnailOverlayBadgeViewModel": {
                "thumbnailBadges": [
                  { "thumbnailBadgeViewModel": { "text": "6 videos" } }
                ]
            }}
          ]
        }
      }
    }
  },
  "metadata": {
    "lockupMetadataViewModel": {
      "title": { "content": "Retro Tech" },
      "menuButton": { "buttonViewModel": { "onTap": { "listItems": [
        { "listItemViewModel": { "title": { "content": "Play all" } } }
      ]}}}
    }
  }
}`

func TestParsePlaylistLockup(t *testing.T) {
	var lockup map[string]any
	if err := json.Unmarshal([]byte(samplePlaylistLockup), &lockup); err != nil {
		t.Fatalf("fixture: %v", err)
	}

	// Repeated because Go randomises map iteration, and the card embeds a
	// context menu whose entries carry their own "content" fields — the same
	// trap the video lockup had. A single pass can pass by luck.
	for i := 0; i < 50; i++ {
		playlist, ok := parsePlaylistLockup(lockup)
		if !ok {
			t.Fatal("playlist lockup was not parsed")
		}
		if playlist.ID != "PLBsP89CPrMeMV1oP42Zn2DrWpnFoSaufA" {
			t.Fatalf("run %d: ID = %q", i, playlist.ID)
		}
		if playlist.Title != "Retro Tech" {
			t.Fatalf("run %d: Title = %q, want %q", i, playlist.Title, "Retro Tech")
		}
		if playlist.VideoCount != 6 {
			t.Fatalf("run %d: VideoCount = %d, want 6", i, playlist.VideoCount)
		}
		if playlist.ThumbnailURL != "https://i9.ytimg.com/s_p/PL.../landscape_maxresdefault.jpg" {
			t.Fatalf("run %d: ThumbnailURL = %q, want the widest source", i, playlist.ThumbnailURL)
		}
	}
}

// A video lockup rides in the same lists and must be skipped by the playlist
// parser, exactly as a playlist lockup is skipped by the video parser.
func TestVideoLockupIsNotAPlaylist(t *testing.T) {
	lockup := map[string]any{
		"contentId":   "abc123",
		"contentType": "LOCKUP_CONTENT_TYPE_VIDEO",
	}
	if _, ok := parsePlaylistLockup(lockup); ok {
		t.Fatal("a video lockup was accepted as a playlist")
	}
}

// A playlist mixes channels, so a video card there needs the uploader's name —
// which rides as the metadata part that is neither a view count nor a date. A
// channel's own Videos tab omits it, and must still parse to an empty name
// rather than mistaking a count for one.
func TestLockupCapturesChannelNameFromAPlaylist(t *testing.T) {
	const withByline = `{
      "contentId": "abc123",
      "contentType": "LOCKUP_CONTENT_TYPE_VIDEO",
      "metadata": { "lockupMetadataViewModel": {
        "title": { "content": "Game Boy" },
        "metadata": { "contentMetadataViewModel": { "metadataRows": [
          { "metadataParts": [
            { "text": { "content": "Marques Brownlee" } },
            { "text": { "content": "9.3M views" } },
            { "text": { "content": "6 years ago" } }
          ]}
        ]}}
      }}
    }`
	var lockup map[string]any
	if err := json.Unmarshal([]byte(withByline), &lockup); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	for i := 0; i < 50; i++ {
		video, ok := parseLockup(lockup)
		if !ok {
			t.Fatal("lockup was not parsed")
		}
		if video.ChannelName != "Marques Brownlee" {
			t.Fatalf("run %d: ChannelName = %q, want %q", i, video.ChannelName, "Marques Brownlee")
		}
		if video.ViewCount != 9_300_000 {
			t.Fatalf("run %d: ViewCount = %d", i, video.ViewCount)
		}
	}

	// The channel's own Videos tab drops the byline; the name stays empty.
	const noByline = `{
      "contentId": "abc123",
      "contentType": "LOCKUP_CONTENT_TYPE_VIDEO",
      "metadata": { "lockupMetadataViewModel": {
        "title": { "content": "Game Boy" },
        "metadata": { "contentMetadataViewModel": { "metadataRows": [
          { "metadataParts": [
            { "text": { "content": "40M views" } },
            { "text": { "content": "7 years ago" } }
          ]}
        ]}}
      }}
    }`
	if err := json.Unmarshal([]byte(noByline), &lockup); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	video, _ := parseLockup(lockup)
	if video.ChannelName != "" {
		t.Errorf("ChannelName = %q, want empty on a channel's own tab", video.ChannelName)
	}
}

func TestParsePlaylistCount(t *testing.T) {
	cases := map[string]int32{
		"6 videos":      6,
		"1 video":       1,
		"1,024 videos":  1024,
		"12:49":         0, // a duration badge, not a count
		"LIVE":          0,
		"Updated today": 0,
		"":              0,
	}
	for input, want := range cases {
		if got := parsePlaylistCount(input); got != want {
			t.Errorf("parsePlaylistCount(%q) = %d, want %d", input, got, want)
		}
	}
}

func TestPlaylistHeaderTitle(t *testing.T) {
	const page = `{
      "header": { "pageHeaderRenderer": { "pageTitle": "Retro Tech" } },
      "contents": {}
    }`
	var node any
	if err := json.Unmarshal([]byte(page), &node); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	if got := playlistHeaderTitle(node); got != "Retro Tech" {
		t.Errorf("playlistHeaderTitle = %q, want %q", got, "Retro Tech")
	}
}

// The web client ships the title through a pageHeaderViewModel instead; the
// title must be found there too.
func TestPlaylistHeaderTitleFromViewModel(t *testing.T) {
	const page = `{
      "contents": { "twoColumnBrowseResultsRenderer": {
        "pageHeaderViewModel": { "title": { "dynamicTextViewModel": { "text": { "content": "Prime Picks!" } } } }
      }}
    }`
	var node any
	if err := json.Unmarshal([]byte(page), &node); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	if got := playlistHeaderTitle(node); got != "Prime Picks!" {
		t.Errorf("playlistHeaderTitle = %q, want %q", got, "Prime Picks!")
	}
}

// A continuation page carries no header; the title comes back empty rather than
// inventing one.
func TestPlaylistHeaderTitleEmptyOnContinuation(t *testing.T) {
	const page = `{ "onResponseReceivedActions": [ { "appendContinuationItemsAction": {} } ] }`
	var node any
	if err := json.Unmarshal([]byte(page), &node); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	if got := playlistHeaderTitle(node); got != "" {
		t.Errorf("playlistHeaderTitle = %q, want empty", got)
	}
}
