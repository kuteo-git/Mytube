package api

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	catalogv1 "github.com/lucnguyen/local-youtube/gen/go/catalog/v1"
)

// The agent asked over the video being watched: its captions read with the
// time of each line, its comments, its chapters, and a moment of it written
// as a time the app turns into a button that seeks there.

// watchedVideo is the video a question is asked over, with the playhead
// when it was asked.
type watchedVideo struct {
	ID          string
	Title       string
	Channel     string
	Description string
	Duration    int
	Position    int
	// Cues are its captions; none when it has none.
	Cues     []vttCue
	Chapters []videoChapter
	comments func(ctx context.Context) ([]videoComment, error)
}

type videoChapter struct {
	Start int    `json:"startSeconds"`
	Title string `json:"title"`
}

type videoComment struct {
	Text  string
	Likes int64
}

// agentThread is the conversation a question belongs to: the profile's own,
// or the profile's over one video.
func agentThread(profile, videoID string) string {
	if videoID == "" {
		return profile
	}
	return profile + "\x00video\x00" + videoID
}

// watchedVideo reads the video asked over: the catalog's row, its captions
// on disk and its chapters as far as they are known.
func (g *Gateway) watchedVideo(ctx context.Context, id string, position float64, english bool) (*watchedVideo, error) {
	resp, err := g.catalog.GetVideo(ctx, connect.NewRequest(&catalogv1.GetVideoRequest{VideoId: id}))
	if err != nil {
		return nil, err
	}
	v := resp.Msg.GetVideo()
	cues, _, _ := g.narrationCues(id)
	w := &watchedVideo{
		ID:          id,
		Title:       v.GetTitle(),
		Channel:     v.GetChannel().GetName(),
		Description: v.GetDescription(),
		Duration:    int(v.GetDurationSeconds()),
		Position:    max(0, int(position)),
		Cues:        cues,
		comments:    func(ctx context.Context) ([]videoComment, error) { return g.topComments(ctx, id) },
	}
	w.Chapters = descriptionChapters(w.Description, w.Duration)
	if kept, ok := g.chapterStore().read(id, english); ok && len(kept.Chapters) > 0 {
		w.Chapters = kept.Chapters
	}
	return w, nil
}

// agentCommentsRead is how many of a video's top comments the agent reads.
const agentCommentsRead = 40

func (g *Gateway) topComments(ctx context.Context, id string) ([]videoComment, error) {
	resp, err := g.catalog.ListComments(ctx, connect.NewRequest(&catalogv1.ListCommentsRequest{
		VideoId:  id,
		Sort:     catalogv1.CommentSort_COMMENT_SORT_TOP,
		PageSize: agentCommentsRead,
	}))
	if err != nil {
		return nil, err
	}
	if len(resp.Msg.GetComments()) == 0 {
		// Nobody has opened its comments yet: read them now, if YouTube
		// answers within the tool's time.
		if _, err := g.importComments(ctx, id); err != nil {
			return nil, nil
		}
		resp, err = g.catalog.ListComments(ctx, connect.NewRequest(&catalogv1.ListCommentsRequest{
			VideoId:  id,
			Sort:     catalogv1.CommentSort_COMMENT_SORT_TOP,
			PageSize: agentCommentsRead,
		}))
		if err != nil {
			return nil, err
		}
	}
	out := make([]videoComment, 0, len(resp.Msg.GetComments()))
	for _, c := range resp.Msg.GetComments() {
		out = append(out, videoComment{Text: c.GetText(), Likes: c.GetLikeCount()})
	}
	return out, nil
}

// videoTools are the tools a question over a video adds.
var videoTools = []agentTool{
	{
		name: "read_video",
		description: "Read what is said in the video they are watching, each line with its time. from and to are times in it, " +
			"as \"12:34\" or \"1:02:03\": leave from empty for its start, leave to empty for where they are now, " +
			"or give to \"end\" for the rest of the video.",
		properties: map[string]any{"from": str("where to start reading, or empty"), "to": str("where to stop, empty for where they are, or \"end\"")},
		run: func(_ context.Context, env agentEnv, raw json.RawMessage) toolResult {
			v := env.q.Video
			if v == nil {
				return toolResult{Text: "read_video: no video is open"}
			}
			if len(v.Cues) == 0 {
				return toolResult{Text: "read_video: this video has no captions, so what is said in it cannot be read."}
			}
			var a struct {
				From string `json:"from"`
				To   string `json:"to"`
			}
			_ = json.Unmarshal(raw, &a)
			from, to := readRange(a.From, a.To, v)
			text := transcriptText(v.Cues, from, to, v.Position, agentTranscriptRunes)
			if text == "" {
				return toolResult{Text: fmt.Sprintf("read_video: nothing is said between %s and %s.", clock(from), clock(to))}
			}
			return toolResult{Text: fmt.Sprintf("read_video from %s to %s says:\n%s", clock(from), clock(to), text)}
		},
	},
	{
		name:        "video_comments",
		description: "Read the top comments under the video they are watching, with their likes.",
		properties:  map[string]any{},
		run: func(ctx context.Context, env agentEnv, _ json.RawMessage) toolResult {
			v := env.q.Video
			if v == nil || v.comments == nil {
				return toolResult{Text: "video_comments: no video is open"}
			}
			comments, err := v.comments(ctx)
			if err != nil {
				return toolResult{Text: "video_comments is not available now"}
			}
			if len(comments) == 0 {
				return toolResult{Text: "video_comments: none have been read for this video."}
			}
			var b strings.Builder
			b.WriteString("video_comments says:\n")
			for _, c := range comments {
				fmt.Fprintf(&b, "- (%d likes) %s\n", c.Likes, clip(strings.Join(strings.Fields(c.Text), " "), 300))
			}
			return toolResult{Text: b.String()}
		},
	},
}

// readRange is read_video's range: from the start to the playhead unless
// told otherwise, within the video.
func readRange(fromArg, toArg string, v *watchedVideo) (int, int) {
	end := v.Duration
	if last := v.Cues[len(v.Cues)-1].End; int(last)+1 > end {
		end = int(last) + 1
	}
	from, _ := parseClock(fromArg)
	to := v.Position
	switch t := strings.ToLower(strings.TrimSpace(toArg)); {
	case t == "end":
		to = end
	case t != "":
		if s, ok := parseClock(t); ok {
			to = s
		}
	}
	if to <= 0 {
		// Asked before it has played: its start is what there is to read.
		to = min(end, 120)
	}
	from = max(0, min(from, end))
	to = max(from, min(to, end))
	return from, to
}

// agentTranscriptRunes is the most of a video's captions one read gives
// the model: about two hours of speech.
const agentTranscriptRunes = 100_000

// transcriptParagraph is how much speech one timed line of a transcript
// holds.
const transcriptParagraph = 30

// transcriptText is what is said between from and to, as lines of about half
// a minute each led by its time ("[12:34] ..."), with a line where they are
// (here, or -1 for none) when the stretch goes past it. Longer than limit,
// every line is cut by the same share, so the whole stretch is still covered.
func transcriptText(cues []vttCue, from, to, here, limit int) string {
	type para struct {
		at   int
		text string
	}
	var paras []para
	for _, c := range cues {
		if c.End < float64(from) || c.Start > float64(to) {
			continue
		}
		text := strings.Join(strings.Fields(c.Text), " ")
		if text == "" {
			continue
		}
		at := int(c.Start)
		if n := len(paras); n > 0 && at-paras[n-1].at < transcriptParagraph {
			paras[n-1].text += " " + text
			continue
		}
		paras = append(paras, para{at: at, text: text})
	}
	total := 0
	for _, p := range paras {
		total += len([]rune(p.text))
	}
	var b strings.Builder
	marked := here < 0 || here <= from || here >= to
	for _, p := range paras {
		if !marked && p.at >= here {
			fmt.Fprintf(&b, "[%s] ▶ THEY ARE HERE. Everything below they have not watched yet: unless they asked for the whole video or its ending, tell nothing of what happens below, only its time and a few words that give nothing away.\n", clock(here))
			marked = true
		}
		text := p.text
		if total > limit {
			text = clip(text, max(20, len([]rune(text))*limit/total))
		}
		fmt.Fprintf(&b, "[%s] %s\n", clock(p.at), text)
	}
	return strings.TrimRight(b.String(), "\n")
}

var clockPattern = regexp.MustCompile(`^\s*(?:(\d{1,2}):)?(\d{1,2}):(\d{2})\s*$`)

// parseClock reads "12:34", "1:02:03" or a number of seconds.
func parseClock(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil && n >= 0 {
		return int(n), true
	}
	m := clockPattern.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	h, _ := strconv.Atoi(m[1])
	mins, _ := strconv.Atoi(m[2])
	secs, _ := strconv.Atoi(m[3])
	if secs > 59 || (m[1] != "" && mins > 59) {
		return 0, false
	}
	return h*3600 + mins*60 + secs, true
}

// descriptionLine is a chapter line in a description: a time and a title,
// either way round.
var (
	descriptionTimeFirst = regexp.MustCompile(`^\s*[\[(]?((?:\d{1,2}:)?\d{1,2}:\d{2})[\])]?\s*[-–—:|.)]?\s*(.+?)\s*$`)
	descriptionTimeLast  = regexp.MustCompile(`^\s*(.+?)\s*[-–—:|]?\s*[\[(]?((?:\d{1,2}:)?\d{1,2}:\d{2})[\])]?\s*$`)
)

// descriptionChapters is the chapters written in a description, the way
// YouTube reads them: at least three, the first at 0:00, each after the one
// before and within the video.
func descriptionChapters(description string, duration int) []videoChapter {
	var out []videoChapter
	for _, line := range strings.Split(description, "\n") {
		at, title, ok := "", "", false
		if m := descriptionTimeFirst.FindStringSubmatch(line); m != nil {
			at, title, ok = m[1], m[2], true
		} else if m := descriptionTimeLast.FindStringSubmatch(line); m != nil {
			at, title, ok = m[2], m[1], true
		}
		if !ok {
			continue
		}
		s, valid := parseClock(at)
		if !valid || (duration > 0 && s >= duration) {
			continue
		}
		if len(out) == 0 && s != 0 {
			continue
		}
		if len(out) > 0 && s <= out[len(out)-1].Start {
			continue
		}
		out = append(out, videoChapter{Start: s, Title: clip(strings.Trim(title, " -–—:|"), 80)})
	}
	if len(out) < 3 {
		return nil
	}
	return out
}

// videoContext is the video asked over, for the model.
func videoContext(v *watchedVideo) string {
	var b strings.Builder
	fmt.Fprintf(&b, "They are watching a video now: %q", v.Title)
	if v.Channel != "" {
		fmt.Fprintf(&b, " by %s", v.Channel)
	}
	if v.Duration > 0 {
		fmt.Fprintf(&b, ", %s long", clock(v.Duration))
	}
	fmt.Fprintf(&b, ". They are at %s.\n", clock(v.Position))
	if len(v.Cues) > 0 {
		b.WriteString("It has captions: read_video reads them.\n")
	} else {
		b.WriteString("It has no captions.\n")
	}
	if len(v.Chapters) > 0 {
		b.WriteString("Its chapters: ")
		for i, c := range v.Chapters {
			if i > 0 {
				b.WriteString("; ")
			}
			fmt.Fprintf(&b, "%s %s", clock(c.Start), c.Title)
		}
		b.WriteString("\n")
	}
	if d := strings.TrimSpace(v.Description); d != "" {
		b.WriteString("Its description: " + clip(strings.Join(strings.Fields(d), " "), 1200) + "\n")
	}
	return b.String()
}

const videoChooseRules = `

%sQuestions about this video (what happens, a summary, what was just said, who or what someone or something in it is, its best, scariest or funniest parts, where something happens, its chapters, what people say about it) are answered from it: call read_video for the part you need (what was just said: from two minutes before where they are, to empty; a summary so far: to empty; the whole video, its ending or a moment anywhere: to "end"), and video_comments for what people say. "Video này", "đoạn này", "vừa nói gì", "tóm tắt" are this video. Anything else is looked up as usual.`

const videoAnswerRules = `

%sFor a question about this video:
- Answer from what read_video and video_comments found: kind "chat", no picks, unless they asked for other videos. Up to 6 short sentences, or a short list of moments, one per line.
- Every moment of the video you mention is written as its time in square brackets right after it, as [12:34] or [1:02:03], taken from the times in what you read: the app turns each into a button that jumps there. Never a time you did not read, never a range.
- They are at %s, and have not watched what comes after. Unless they ask for the whole video, its ending or what comes next, never tell what is said or happens after there, not even who or what it is about: a moment after it gets only its time and how it feels, never who is in it or what happens ("một đoạn rất căng ở [38:12]", "tới [52:10] là rùng rợn nhất"; not "đoạn oan hồn kéo tới lán ở [44:48]").
- If it has no captions, say so in a few words and answer from its title, description and comments only, with no times.
- "seek" in line 1: the time of the one moment they asked to go to or see ("tới đoạn X", "đoạn Y ở đâu"), when what you read clearly shows it; else "".
- Square brackets also hold times of this video.`

// chooseVideoRules and answerVideoRules are the rules a question over a
// video adds to the prompts, or nothing.
func chooseVideoRules(v *watchedVideo) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf(videoChooseRules, videoContext(v))
}

func answerVideoRules(v *watchedVideo) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf(videoAnswerRules, videoContext(v), clock(v.Position))
}

var (
	// videoTime is a time the answer wrote, perhaps as a range, of which
	// the start is the moment.
	videoTime = regexp.MustCompile(`\[\s*((?:\d{1,2}:)?\d{1,2}:\d{2})(?:\s*[-–—]\s*(?:\d{1,2}:)?\d{1,2}:\d{2})?\s*\]`)
	// videoTimePartial is the start of one not yet whole.
	videoTimePartial = regexp.MustCompile(`\[[\s\dc:,\-–—]*$`)
	// displayTime is a time as the app reads it: ⟦@754⟧ is 12:34.
	displayTime = regexp.MustCompile(`⟦@(\d+)⟧`)
)

// timesFor turns the answer's [12:34] into ⟦@754⟧ when it is within the
// video, and into the plain time when it is not.
func timesFor(text string, duration int) string {
	return videoTime.ReplaceAllStringFunc(text, func(m string) string {
		at := videoTime.FindStringSubmatch(m)[1]
		s, ok := parseClock(at)
		if !ok || (duration > 0 && s > duration) {
			return at
		}
		return fmt.Sprintf("⟦@%d⟧", s)
	})
}

// seekOf is line 1's "seek", in seconds, when it is a time in the video.
func seekOf(seek string, v *watchedVideo) (int, bool) {
	if v == nil {
		return 0, false
	}
	s, ok := parseClock(seek)
	if !ok || (v.Duration > 0 && s > v.Duration) {
		return 0, false
	}
	return s, true
}
