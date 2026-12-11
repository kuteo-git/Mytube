package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// translationStyle is the voice one video's translation is read in, chosen
// from the player for that video alone.
//
// Four, and one of them is not a choice of voice but of model: the draft is
// whatever the background sweep's local model wrote (cold_translate.go), and the
// three others are the configured model asked for a register. A stand-up set
// read in the draft's voice and a lecture read in a crude one are both wrong,
// and only the person watching knows which video is which, so the choice is per
// video and never a setting.
//
// Each keeps its own partition of the cache, so choosing one costs a
// translation the first time and nothing after: switching back finds the
// earlier voice's work, and a voice left half done is carried on from where it
// stopped.
type translationStyle string

const (
	styleDraft    translationStyle = "draft"
	styleStandard translationStyle = "chuan"
	stylePlayful  translationStyle = "lay"
	styleCrude    translationStyle = "bua"
)

// translationStyles is every style, in the order the menus list them.
var translationStyles = []translationStyle{styleDraft, styleStandard, stylePlayful, styleCrude}

// parseTranslationStyle reads a style id off the wire. Anything it does not
// know is refused rather than taken for the draft: a client asking for a voice
// this server has never heard of is asking for something it will not get.
func parseTranslationStyle(raw string) (translationStyle, bool) {
	for _, s := range translationStyles {
		if string(s) == strings.TrimSpace(raw) {
			return s, true
		}
	}
	return "", false
}

// The three voices. Written in English for the reason the sidecar's prompt is
// (translate_server.py): the model reads fewer tokens that way, and this is
// prepended to every batch. Each replaces the sidecar's DEFAULT_STYLE only; the
// terms, the format and the time budget after it are rules no voice overrides.
//
// Each voice fixes what the speaker and the viewer are called, for every
// line. Batches are translated apart, and a voice that named only the viewer
// had a batch of plain lines fall back to "tôi" between lines of "tao".
//
// The playful and crude voices follow the source's own heat. The household
// asked for the joke and the swearing to come through, not to be added: a
// clean line stays clean in every voice, only less stiff.
const (
	standardPrompt = `Style:
- Pronouns are this voice's, in EVERY line: the speaker calls himself "tôi"
  (plural "chúng tôi") and the viewer or the person spoken to "bạn" (plural
  "các bạn"). Never "mình", "anh", "chị" or "quý vị" for them. Words quoted
  from someone else (a statement, a sign, a document) keep their own voice.
- Natural, neutral Vietnamese, the register of good film subtitles: clear,
  accurate, neither stiff nor jokey.
- Translate idioms and figures of speech by their MEANING, never literally.
- Keep the EXACT original meaning: do NOT add ideas, do NOT comment.
- Profanity is translated, not dropped, at the same strength as the original.`

	playfulPrompt = `Style:
- Pronouns are this voice's, in EVERY line, plain or playful: the speaker
  calls himself "mình" (plural "bọn mình") and the viewer or the person spoken
  to "bạn" (plural "mọi người" or "các bạn"). Never "tôi", "anh", "chị" or
  "quý vị" for them. Words quoted from someone else (a statement, a sign, a
  document) keep their own voice.
- Casual, lively, teasing Vietnamese, the way friends talk; everyday slang and
  social-media phrasing are welcome. Never word by word.
- Jokes, puns and wordplay are carried over as Vietnamese jokes that land, not
  explained and not translated literally.
- Match the original's energy: where the speaker is playful, be playful; where
  a line is plain, keep it plain and only less stiff. Do NOT add jokes, ideas
  or comments the original does not have.
- Profanity is translated at the same strength as the original, no stronger.`

	crudePrompt = `Style:
- Pronouns are this voice's, in EVERY line, clean or not: the speaker calls
  himself "tao" (plural "bọn tao") and the viewer or the person spoken to
  "mày" (plural "bọn mày"). Never "tôi", "mình", "bạn" or "các bạn" for them.
  Words quoted from someone else (a statement, a sign, a document) keep their
  own voice.
- Raw, street Vietnamese, the way a comic talks on stage. Never word by word,
  never polite where the original is not.
- Swearing, insults and sexual jokes are translated in full with real
  Vietnamese swearing (đéo, vãi, đm, vl and the like) at the SAME strength as
  the original. Never soften, censor or skip them.
- Do NOT make a line cruder than the original: a clean line stays clean, only
  blunt. Keep the EXACT meaning; do NOT add jokes, ideas or comments.`
)

// prompt is the style text sent to the sidecar. The draft sends none, so the
// sidecar's DEFAULT_STYLE applies, which is what every line in the draft was
// written with before there were styles.
func (s translationStyle) prompt() string {
	switch s {
	case styleStandard:
		return standardPrompt
	case stylePlayful:
		return playfulPrompt
	case styleCrude:
		return crudePrompt
	}
	return ""
}

// stylePartition is where a style's lines are kept in the cache.
//
// The draft keeps the partition every translation lived in before there were
// styles, named after the configured model: what is already on disk is mostly
// the local model's work, so it is the draft without being moved. The voices
// are named after themselves and not after a model or a hash of their prompt,
// so retuning a prompt or changing the model keeps what was translated.
func stylePartition(model string, s translationStyle) string {
	if s == styleDraft {
		return narrationPartition(model)
	}
	return "style:" + string(s)
}

// videoStyleFile records the style chosen for one video, beside its media.
const videoStyleFile = "translation-style.json"

// readVideoStyle is the style chosen for this video, or the draft when nobody
// has chosen one (or the record cannot be read).
func readVideoStyle(root, videoID string) translationStyle {
	dir, err := safeVideoDir(root, videoID)
	if err != nil {
		return styleDraft
	}
	raw, err := os.ReadFile(filepath.Join(dir, videoStyleFile))
	if err != nil {
		return styleDraft
	}
	var body struct {
		Style string `json:"style"`
	}
	if json.Unmarshal(raw, &body) != nil {
		return styleDraft
	}
	if s, ok := parseTranslationStyle(body.Style); ok {
		return s
	}
	return styleDraft
}

func writeVideoStyle(root, videoID string, s translationStyle) error {
	dir, err := safeVideoDir(root, videoID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	blob, err := json.Marshal(map[string]string{"style": string(s)})
	if err != nil {
		return err
	}
	path := filepath.Join(dir, videoStyleFile)
	return withFileLock(path, func() error { return writeFileAtomic(path, blob) })
}

// styleTranslations is what a video shows and says in a style: the style's own
// lines, and the draft's under every line the style has not reached yet.
// owned is the lines the style itself has, which is what a pass in it still
// has to ask for the rest of.
//
// The draft beneath is the household's choice: a voice half done reads the
// draft where it has nothing of its own, rather than falling silent.
func styleTranslations(root, videoID, model string, s translationStyle, cues []vttCue) (shown map[string]string, owned map[string]bool) {
	own := cachedFor(root, videoID, stylePartition(model, s), cues)
	owned = make(map[string]bool, len(own))
	for text := range own {
		owned[text] = true
	}
	if s == styleDraft {
		return own, owned
	}
	shown = cachedFor(root, videoID, stylePartition(model, styleDraft), cues)
	for text, line := range own {
		shown[text] = line
	}
	return shown, owned
}

// cachedFor reads one partition as this video's cues, under either key.
func cachedFor(root, videoID, partition string, cues []vttCue) map[string]string {
	cached, err := readNarrationCache(root, videoID, partition)
	if err != nil {
		return map[string]string{}
	}
	return seedTranslations(cached, cues)
}

// styleProgress is one style's row in the menu.
type styleProgress struct {
	ID         translationStyle `json:"id"`
	Partition  string           `json:"partition"`
	Translated int              `json:"translated"`
	Total      int              `json:"total"`
}

// videoTranslation is what a player needs to draw the translation menu and to
// read and write the cache in the chosen style.
type videoTranslation struct {
	Style translationStyle `json:"style"`
	// Translates is false for a video whose captions are already Vietnamese,
	// or that has none: there is nothing to translate and no menu to draw.
	Translates bool `json:"translates"`
	// Configured is whether a translation model is set at all. Without one no
	// style can be translated into.
	Configured bool            `json:"configured"`
	Styles     []styleProgress `json:"styles"`
}

func (g *Gateway) videoTranslation(videoID string) (videoTranslation, error) {
	cfg := loadTranslateConfig(g.translateConfigPath())
	out := videoTranslation{
		Style:      readVideoStyle(g.mediaRoot, videoID),
		Configured: strings.TrimSpace(cfg.Model) != "",
		Styles:     make([]styleProgress, 0, len(translationStyles)),
	}
	cues, translate, err := g.narrationCues(videoID)
	if err != nil {
		return out, err
	}
	out.Translates = translate && len(cues) > 0
	for _, s := range translationStyles {
		row := styleProgress{ID: s, Partition: stylePartition(cfg.Model, s), Total: len(cues)}
		if out.Translates {
			row.Translated = coldTranslatedCount(cues, cachedFor(g.mediaRoot, videoID, row.Partition, cues))
		}
		out.Styles = append(out.Styles, row)
	}
	return out, nil
}

// handleGetTranslation answers which style this video is read in, and how far
// each style has got.
func (g *Gateway) handleGetTranslation(w http.ResponseWriter, r *http.Request) {
	videoID := r.PathValue("id")
	if _, err := safeVideoDir(g.mediaRoot, videoID); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad video id"})
		return
	}
	// A video with no folder or no captions is answered, not refused: it
	// translates nothing, and the menu is not drawn for it.
	out, _ := g.videoTranslation(videoID)
	writeJSON(w, http.StatusOK, out)
}

// handlePutTranslation chooses the style a video is read in, and starts
// nothing: the web player translates in the browser and asks for this before
// its own pass. The phone chooses through the narration pass instead
// (`POST …/narration?style=`), which records the same choice.
func (g *Gateway) handlePutTranslation(w http.ResponseWriter, r *http.Request) {
	videoID := r.PathValue("id")
	if _, err := safeVideoDir(g.mediaRoot, videoID); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad video id"})
		return
	}
	var body struct {
		Style string `json:"style"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad body"})
		return
	}
	s, ok := parseTranslationStyle(body.Style)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unknown style"})
		return
	}
	if err := writeVideoStyle(g.mediaRoot, videoID, s); err != nil {
		g.logger.Warn("video style write", "video", videoID, "error", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "cache unavailable"})
		return
	}
	g.logger.Info("translation style", "video", videoID, "style", s)
	out, _ := g.videoTranslation(videoID)
	writeJSON(w, http.StatusOK, out)
}
