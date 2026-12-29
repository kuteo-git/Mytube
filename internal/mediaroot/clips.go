package mediaroot

import "strings"

// ClipsFolder is where the clips themselves are, under the media root.
const ClipsFolder = "short"

// A TikTok clip is no video of the library, and has one folder there all the
// same, for its captions, their translation and the narration's sound: what
// reads and speaks a video's captions then does a clip's. The clips service
// makes the folder with the clip and removes it with the clip.
const clipPrefix = "clip-"

// ClipFolder is the folder of the clip's name under the media root, and the
// id a clip goes by wherever a video's is asked for.
func ClipFolder(clipID string) string { return clipPrefix + clipID }

// ClipID is the clip a folder is for, and false for any other folder. YouTube's
// ids are eleven characters and may begin the same; a clip's is all digits,
// and longer.
func ClipID(folder string) (string, bool) {
	id, is := strings.CutPrefix(folder, clipPrefix)
	if !is || len(folder) == youTubeIDLength || id == "" || strings.Trim(id, "0123456789") != "" {
		return "", false
	}
	return id, true
}

const youTubeIDLength = 11
