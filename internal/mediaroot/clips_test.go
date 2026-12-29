package mediaroot

import "testing"

func TestAClipsFolderIsNoVideos(t *testing.T) {
	if id, is := ClipID(ClipFolder("7720719284049022221")); !is || id != "7720719284049022221" {
		t.Fatalf("%q, %v", id, is)
	}
	// The third is a YouTube id that could be.
	for _, folder := range []string{"clip-", "clip-a1", "clip-123456", "plex-12", "clip-7/..", "dQw4w9WgXcQ"} {
		if id, is := ClipID(folder); is {
			t.Errorf("%q was taken for clip %q", folder, id)
		}
	}
}
